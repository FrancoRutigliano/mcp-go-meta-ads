package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mashats/meta-ads-manager/internal/domain"
)

const (
	accountFields  = "name,account_status,disable_reason,spend_cap,amount_spent,currency"
	adIssueFields  = "id,name,campaign_id,effective_status,issues_info{error_summary,error_message}"
	activityFields = "event_type,translated_event_type,event_time,object_name,actor_name,extra_data"
	// activityTimeLayout es el ISO 8601 con offset (+0000) de la Graph API.
	activityTimeLayout = "2006-01-02T15:04:05-0700"
)

type rawAccount struct {
	Name          string `json:"name"`
	AccountStatus int    `json:"account_status"`
	DisableReason int    `json:"disable_reason"`
	SpendCap      string `json:"spend_cap"`
	AmountSpent   string `json:"amount_spent"`
	Currency      string `json:"currency"`
}

// GetAccountInfo implementa ports.MetaReader.
func (c *Client) GetAccountInfo(ctx context.Context) (domain.AccountInfo, error) {
	const op = "meta.GetAccountInfo"

	params := url.Values{}
	params.Set("fields", accountFields)
	body, err := c.get(ctx, c.accountID, params, op)
	if err != nil {
		return domain.AccountInfo{}, err
	}
	var ra rawAccount
	if err := json.Unmarshal(body, &ra); err != nil {
		return domain.AccountInfo{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("parse: %w", err))
	}
	return ra.toDomain(op)
}

func (ra rawAccount) toDomain(op string) (domain.AccountInfo, error) {
	spent, err := moneyOrZero(ra.AmountSpent)
	if err != nil {
		return domain.AccountInfo{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("amount_spent: %w", err))
	}
	limit, err := moneyOrZero(ra.SpendCap)
	if err != nil {
		return domain.AccountInfo{}, domain.NewError(domain.KindUpstream, op, fmt.Errorf("spend_cap: %w", err))
	}
	info := domain.AccountInfo{
		Name:          ra.Name,
		Status:        domain.AccountStatus(ra.AccountStatus),
		DisableReason: ra.DisableReason,
		AmountSpent:   spent,
		Currency:      ra.Currency,
	}
	if !limit.IsZero() {
		info.SpendCap = &limit
	}
	return info, nil
}

// moneyOrZero interpreta un monto en unidades menores; vacío es cero y un valor
// ilegible es error, nunca un cero silencioso.
func moneyOrZero(raw string) (domain.Money, error) {
	if strings.TrimSpace(raw) == "" {
		return domain.Money{}, nil
	}
	return domain.ParseMoneyMinorUnits(raw)
}

type rawAdIssue struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	CampaignID      string `json:"campaign_id"`
	EffectiveStatus string `json:"effective_status"`
	IssuesInfo      []struct {
		Summary string `json:"error_summary"`
		Message string `json:"error_message"`
	} `json:"issues_info"`
}

// ListAdIssues implementa ports.MetaReader: anuncios con problemas o rechazados.
func (c *Client) ListAdIssues(ctx context.Context) ([]domain.AdIssue, error) {
	const op = "meta.ListAdIssues"

	params := url.Values{}
	params.Set("fields", adIssueFields)
	params.Set("effective_status", `["WITH_ISSUES","DISAPPROVED"]`)
	rows, _, err := fetchAllPages[rawAdIssue](ctx, c, c.accountID+"/ads", params, op)
	if err != nil {
		return nil, err
	}
	out := make([]domain.AdIssue, 0, len(rows))
	for _, r := range rows {
		issue := domain.AdIssue{AdID: r.ID, AdName: r.Name, CampaignID: r.CampaignID, Status: r.EffectiveStatus}
		if len(r.IssuesInfo) > 0 {
			issue.Summary = r.IssuesInfo[0].Summary
			issue.Message = r.IssuesInfo[0].Message
		}
		out = append(out, issue)
	}
	return out, nil
}

type rawActivity struct {
	EventType  string `json:"event_type"`
	Translated string `json:"translated_event_type"`
	EventTime  string `json:"event_time"`
	ObjectName string `json:"object_name"`
	ActorName  string `json:"actor_name"`
	ExtraData  string `json:"extra_data"`
}

// ListActivities implementa ports.MetaReader: cambios en la cuenta desde since.
func (c *Client) ListActivities(ctx context.Context, since time.Time) ([]domain.Activity, error) {
	const op = "meta.ListActivities"

	params := url.Values{}
	params.Set("fields", activityFields)
	params.Set("since", strconv.FormatInt(since.Unix(), 10))
	rows, _, err := fetchAllPages[rawActivity](ctx, c, c.accountID+"/activities", params, op)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Activity, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDomain())
	}
	return out, nil
}

func (r rawActivity) toDomain() domain.Activity {
	a := domain.Activity{
		Type:        r.EventType,
		Description: r.Translated,
		ObjectName:  r.ObjectName,
		Actor:       r.ActorName,
	}
	if t, err := time.Parse(activityTimeLayout, r.EventTime); err == nil {
		a.Time = t.UTC()
	}
	// extra_data es un JSON dentro de un string; si no se puede leer, el cambio
	// se muestra igual, sin valores anterior/nuevo.
	var extra struct {
		Old json.RawMessage `json:"old_value"`
		New json.RawMessage `json:"new_value"`
	}
	if json.Unmarshal([]byte(r.ExtraData), &extra) == nil {
		a.OldValue = scalarText(extra.Old)
		a.NewValue = scalarText(extra.New)
	}
	return a
}

// scalarText devuelve un string o número JSON como texto; objetos y null, vacío.
func scalarText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}
