package mailcampaign

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// La prueba obligatoria (DECISIONES.md #63): antes de aprobar una campaña,
// cada versión sale a los mails de confianza de Franco y él marca en la
// página de aprobación que la vio. La prueba vale para el contenido que
// tenía al salir: si el mail cambia, hay que mandar otra.

// TestStatus es el estado de una prueba.
type TestStatus string

const (
	// TestSending: reservada en el tope del día, saliendo.
	TestSending TestStatus = "sending"
	// TestSent: salieron todos sus mails.
	TestSent TestStatus = "sent"
	// TestFailed: algún mail no salió; no habilita la aprobación.
	TestFailed TestStatus = "failed"
)

// Errores de la prueba. Los mensajes los lee Franco o Duet.
var (
	ErrTestMissing       = errors.New("falta la prueba: antes de aprobar, la campaña tiene que salir a tu mail (pedile a Duet send_test_mail)")
	ErrTestOutdated      = errors.New("la campaña cambió desde la última prueba: pedile a Duet otra prueba (send_test_mail) antes de aprobar")
	ErrTestNotChecked    = errors.New("marcá que recibiste la prueba en tu mail y está bien antes de poner el código")
	ErrNoTestRecipients  = errors.New("no hay mails de prueba: Franco tiene que cargar TEST_MAIL_RECIPIENTS en Railway")
	ErrTestCapReached    = errors.New("la prueba no entra en el cupo diario de mails de prueba: probá mañana o pedile a Franco que lo suba (get_mail_quota da el link)")
	ErrTestNotForPending = errors.New("sólo se prueba una campaña pendiente de aprobación")
	ErrTestAlreadySent   = errors.New("la prueba de este mismo contenido ya salió hoy: revisá tu mail (también spam y promociones); se puede repetir mañana o cuando cambie la campaña")
)

// TestMail es una prueba de una campaña.
type TestMail struct {
	ID          int64
	CampaignID  int64
	Fingerprint string // huella del contenido que salió
	Mails       int    // mails reservados en el tope (versiones x destinatarios)
	Status      TestStatus
	Detail      string
	CreatedAt   time.Time
}

// Finished devuelve la prueba terminada con status, contando sólo los
// mails que se intentaron.
func (t TestMail) Finished(status TestStatus, attempted int, detail string) TestMail {
	out := t
	out.Status, out.Mails, out.Detail = status, attempted, detail
	return out
}

// Fingerprint es la huella del contenido de un mail: cambia si cambia
// cualquier parte. Cada parte lleva su largo, así "ab"+"c" ≠ "a"+"bc".
func Fingerprint(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p)) + ":" + p + ";"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// CheckTest es el check obligatorio antes de pedir el código: la última
// prueba que salió tiene que ser del contenido actual, y Franco tiene que
// haber marcado esa misma prueba (seen es la huella que marcó).
func CheckTest(last TestMail, found bool, current, seen string) error {
	switch {
	case !found:
		return ErrTestMissing
	case last.Fingerprint != current:
		return ErrTestOutdated
	case seen == "":
		return ErrTestNotChecked
	case seen != current:
		return ErrTestOutdated
	}
	return nil
}
