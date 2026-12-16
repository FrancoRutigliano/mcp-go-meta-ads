package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
	"github.com/mashats/meta-ads-manager/internal/domain/customer"
)

var custNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func custRecord(id int64, orders int, spent int64, daysAgo int, marketing bool) customer.Record {
	r := customer.Record{
		Customer: customer.Customer{ID: id, Name: fmt.Sprintf("ana%d pérez", id), Email: fmt.Sprintf("c%d@x.com", id),
			AcceptsMarketing: marketing, CreatedAt: custNow.AddDate(-1, 0, 0)},
		PaidOrders: orders, Spent: domain.Money{Cents: spent * 100},
	}
	if orders > 0 {
		last := custNow.AddDate(0, 0, -daysAgo)
		r.FirstPaidAt, r.LastPaidAt = &last, &last
	}
	return r
}

func TestCustomers_ReplaceCountAndBatches(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	many := make([]customer.Record, 0, customerBatch+3)
	for i := int64(1); i <= customerBatch+3; i++ {
		many = append(many, custRecord(i, 0, 0, 0, false))
	}
	if err := s.ReplaceCustomers(ctx, many, custNow); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CustomerCount(ctx); err != nil || n != customerBatch+3 {
		t.Fatalf("count = %d %v", n, err)
	}
	if err := s.ReplaceCustomers(ctx, many[:2], custNow); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CustomerCount(ctx); n != 2 {
		t.Fatalf("la copia nueva no reemplazó a la vieja: %d", n)
	}
}

func TestCustomers_OverviewAndSegments(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	records := []customer.Record{
		custRecord(1, 0, 0, 0, true),       // nunca compró
		custRecord(2, 1, 1000, 10, true),   // reciente
		custRecord(3, 3, 9000, 100, false), // recompra, hace 100 días
		custRecord(4, 2, 5000, 400, true),  // recompra, hace más de un año
		custRecord(5, 1, 2000, 30, true),   // justo 30 días: tramo 30 a 90
		custRecord(6, 1, 1500, 200, false), // hace 200 días
	}
	if err := s.ReplaceCustomers(ctx, records, custNow); err != nil {
		t.Fatal(err)
	}
	o, err := s.CustomerOverview(ctx, custNow)
	if err != nil {
		t.Fatal(err)
	}
	if o.Customers != 6 || o.WithMarketing != 4 || o.Buyers != 5 || o.RepeatBuyers != 2 || o.NeverBought != 1 {
		t.Fatalf("overview = %+v", o)
	}
	wantBuckets := []int{1, 1, 1, 1, 1}
	for i, b := range o.ByRecency {
		if b.Customers != wantBuckets[i] {
			t.Fatalf("tramo %q = %d, todos = %+v", b.Label, b.Customers, o.ByRecency)
		}
	}

	two, ninety := 2, 90
	seg, err := s.FindCustomers(ctx, customer.Filter{MinOrders: &two, NotBoughtInDays: &ninety, Limit: 1}, custNow)
	if err != nil {
		t.Fatal(err)
	}
	if seg.Customers != 2 || seg.WithMarketing != 1 || seg.Spent.Cents != 1400000 || len(seg.Examples) != 1 {
		t.Fatalf("segmento = %+v", seg)
	}
	ex := seg.Examples[0]
	if ex.CustomerID != 3 || ex.FirstName != "Ana3" || ex.PaidOrders != 3 || ex.LastPaidAt == nil {
		t.Fatalf("ejemplo = %+v", ex)
	}

	zero, thirty := 0, 31
	never, err := s.FindCustomers(ctx, customer.Filter{MaxOrders: &zero}, custNow)
	if err != nil || never.Customers != 1 || never.Examples[0].LastPaidAt != nil {
		t.Fatalf("nunca compraron = %+v %v", never, err)
	}
	recent, err := s.FindCustomers(ctx, customer.Filter{BoughtWithinDays: &thirty, OnlyMarketing: true}, custNow)
	if err != nil || recent.Customers != 2 {
		t.Fatalf("recientes = %+v %v", recent, err)
	}
}

func TestCustomers_RedactDeletesAndBlocksRecopy(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	if err := s.ReplaceCustomers(ctx, []customer.Record{custRecord(1, 1, 10, 1, true), custRecord(2, 0, 0, 0, true)}, custNow); err != nil {
		t.Fatal(err)
	}
	pendingID := insertRecoveryRow(t, s, 50, "C1@x.com", "pending")
	sentID := insertRecoveryRow(t, s, 51, "c1@x.com", "sent")
	otherID := insertRecoveryRow(t, s, 52, "otra@x.com", "pending")

	r := customer.Redaction{CustomerID: 1, Email: " C1@X.com ", OrderIDs: []int64{900}}
	if err := s.RedactCustomer(ctx, r, custNow); err != nil {
		t.Fatal(err)
	}
	if err := s.RedactCustomer(ctx, r, custNow); err != nil {
		t.Fatalf("repetir el borrado: %v", err)
	}
	if n, _ := s.CustomerCount(ctx); n != 1 {
		t.Fatalf("clientes = %d", n)
	}
	assertRecovery(t, s, pendingID, "", "skipped")
	assertRecovery(t, s, sentID, "", "sent")
	assertRecovery(t, s, otherID, "otra@x.com", "pending")

	redacted, err := s.RedactedCustomerIDs(ctx)
	if err != nil || !redacted[1] || len(redacted) != 1 {
		t.Fatalf("borrados = %v %v", redacted, err)
	}
	// Aunque la copia lo traiga de nuevo, no se guarda.
	if err := s.ReplaceCustomers(ctx, []customer.Record{custRecord(1, 1, 10, 1, true)}, custNow); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CustomerCount(ctx); n != 0 {
		t.Fatalf("el borrado volvió a la copia: %d", n)
	}
	if err := s.RedactCustomer(ctx, customer.Redaction{}, custNow); domain.KindOf(err) != domain.KindInvalidInput {
		t.Fatalf("sin id: %v", err)
	}
}

func TestCustomers_RedactStore(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	if err := s.ReplaceCustomers(ctx, []customer.Record{custRecord(1, 0, 0, 0, true)}, custNow); err != nil {
		t.Fatal(err)
	}
	id := insertRecoveryRow(t, s, 60, "x@x.com", "pending")
	if err := s.RedactStore(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CustomerCount(ctx); n != 0 {
		t.Fatalf("clientes = %d", n)
	}
	assertRecovery(t, s, id, "", "skipped")
}

func TestCustomers_Syncs(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	if _, ok, err := s.LastCustomerSync(ctx); err != nil || ok {
		t.Fatalf("sin corridas: %v %v", ok, err)
	}
	good := customer.Sync{StartedAt: custNow, FinishedAt: custNow.Add(time.Minute), OK: true, Customers: 10, PaidOrders: 4}
	bad := customer.Sync{StartedAt: custNow.Add(time.Hour), FinishedAt: custNow.Add(time.Hour + time.Minute), Detail: "429"}
	for _, c := range []customer.Sync{good, bad} {
		if err := s.RecordCustomerSync(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	last, ok, err := s.LastCustomerSync(ctx)
	if err != nil || !ok || last.OK || last.Detail != "429" {
		t.Fatalf("última = %+v %v %v", last, ok, err)
	}
	lastGood, ok, err := s.LastGoodCustomerSync(ctx)
	if err != nil || !ok || !lastGood.OK || lastGood.Customers != 10 || !lastGood.FinishedAt.Equal(good.FinishedAt) {
		t.Fatalf("última buena = %+v %v %v", lastGood, ok, err)
	}
}

func insertRecoveryRow(t *testing.T, s *Store, checkout int64, to, status string) int64 {
	t.Helper()
	var id int64
	err := s.db.QueryRowContext(context.Background(), `INSERT INTO recovery_emails
 (checkout_id, recipient, contact_name, subject, body, checkout_url, status, created_at)
 VALUES ($1, $2, 'Ana', 'Hola', 'Cuerpo', 'https://x', $3, $4) RETURNING id`, checkout, to, status, custNow).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func assertRecovery(t *testing.T, s *Store, id int64, wantTo, wantStatus string) {
	t.Helper()
	var to, name, status string
	err := s.db.QueryRowContext(context.Background(),
		`SELECT recipient, contact_name, status FROM recovery_emails WHERE id = $1`, id).Scan(&to, &name, &status)
	if err != nil {
		t.Fatal(err)
	}
	if to != wantTo || status != wantStatus || (wantTo == "" && name != "") {
		t.Fatalf("mail %d = %q %q %q", id, to, name, status)
	}
	if wantTo == "" {
		var subject, body, link string
		err := s.db.QueryRowContext(context.Background(),
			`SELECT subject, body, checkout_url FROM recovery_emails WHERE id = $1`, id).Scan(&subject, &body, &link)
		if err != nil || subject != "" || body != "" || link != "" {
			t.Fatalf("mail %d quedó con datos: %q %q %q %v", id, subject, body, link, err)
		}
	}
}

func TestCustomers_RedactStoreWaitsForRunningCopy(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	// Una copia en curso: tiene el bloqueo y filas nuevas sin confirmar.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Si el test falla antes del Commit, la transacción no queda abierta
	// trabando la limpieza de la base.
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE customer_redactions IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	if err := insertCustomers(ctx, tx, []customer.Record{custRecord(1, 0, 0, 0, true)}, custNow); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.RedactStore(ctx) }()
	select {
	case err := <-done:
		t.Fatalf("el borrado no esperó a la copia: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CustomerCount(ctx); n != 0 {
		t.Fatalf("quedaron %d clientes de la copia en curso", n)
	}
}

func TestCustomers_SyncRetention(t *testing.T) {
	s, ctx := migratedStore(t), context.Background()
	old := customer.Sync{StartedAt: custNow.AddDate(0, 0, -100), FinishedAt: custNow.AddDate(0, 0, -100), OK: true}
	if err := s.RecordCustomerSync(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCustomerSync(ctx, customer.Sync{StartedAt: custNow, FinishedAt: custNow}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.LastGoodCustomerSync(ctx); err != nil || ok {
		t.Fatalf("la corrida de hace 100 días tenía que borrarse: %v %v", ok, err)
	}
}
