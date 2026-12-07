//go:build windows

package main

import "testing"

func TestGetLangStateIncludesRegionalFormat(t *testing.T) {
	st, err := getLangState()
	if err != nil {
		t.Fatalf("getLangState failed: %v", err)
	}
	if len(st.Tags) == 0 {
		t.Fatalf("expected non-empty Tags")
	}
	if st.Culture == "" {
		t.Fatalf("expected non-empty Culture")
	}
	if st.CultureOptOut == nil {
		t.Fatalf("expected non-nil CultureOptOut")
	}
	if len(st.Intl) == 0 || st.Intl["sShortDate"] == "" || st.Intl["LocaleName"] == "" {
		t.Fatalf("expected Intl registry values, got %+v", st.Intl)
	}
	t.Logf("tags=%v culture=%s optOut=%v shortDate=%s longDate=%s",
		st.Tags, st.Culture, *st.CultureOptOut, st.Intl["sShortDate"], st.Intl["sLongDate"])
}

func TestNonAdminBlocked(t *testing.T) {
	if isAdmin() {
		t.Skip("running elevated")
	}
	app := NewApp()
	for _, tc := range []struct{ id, opt string }{
		{"dns", "cloudflare"},
		{"timezone", ""},
		{"language", ""},
	} {
		if _, err := app.FixItem(tc.id, tc.opt, true); err == nil || err.Error() != errNeedAdmin {
			t.Fatalf("FixItem(%q) err = %v, want %s", tc.id, err, errNeedAdmin)
		}
		if _, err := app.RestoreItem(tc.id, true); err == nil || err.Error() != errNeedAdmin {
			t.Fatalf("RestoreItem(%q) err = %v, want %s", tc.id, err, errNeedAdmin)
		}
	}
}
