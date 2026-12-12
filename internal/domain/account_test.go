package domain

import "testing"

func TestAccountStatus_IsActive(t *testing.T) {
	if !AccountActive.IsActive() {
		t.Error("1 debe ser activa")
	}
	for _, s := range []AccountStatus{AccountDisabled, AccountUnsettled, AccountPendingRiskReview, AccountClosed} {
		if s.IsActive() {
			t.Errorf("%d no debe ser activa", s)
		}
	}
}

func TestAccountInfo_SpendCapUsage(t *testing.T) {
	cap := Money{Cents: 50_000_000}
	cases := []struct {
		name string
		info AccountInfo
		want *float64
	}{
		{"sin límite", AccountInfo{AmountSpent: Money{Cents: 100}}, nil},
		{"63%", AccountInfo{SpendCap: &cap, AmountSpent: Money{Cents: 31_500_000}}, ptrF(0.63)},
		{"límite cero es sin límite", AccountInfo{SpendCap: &Money{}, AmountSpent: Money{Cents: 1}}, nil},
	}
	for _, tc := range cases {
		got := tc.info.SpendCapUsage()
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: SpendCapUsage = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func ptrF(v float64) *float64 { return &v }
