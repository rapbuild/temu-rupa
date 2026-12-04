package main

import (
	"crypto/sha512"
	"encoding/hex"
	"testing"
)

func TestRupiahExact(t *testing.T) {
	for _, s := range []string{"145000", "145000.0", "145000.00"} {
		if n, ok := rupiah(s); !ok || n != 145000 {
			t.Errorf("valid amount %s", s)
		}
	}
	for _, s := range []string{"", "-1", "1e5", "1.01", "10.000", "NaN", "1,000"} {
		if _, ok := rupiah(s); ok {
			t.Errorf("unexpected amount %q", s)
		}
	}
}
func sign(n *notice, key string) {
	sum := sha512.Sum512([]byte(n.ID + n.Code + n.Gross + key))
	n.Signature = hex.EncodeToString(sum[:])
}
func TestNotificationSignature(t *testing.T) {
	n := notice{ID: "TR-0123456789ABCDEF01234567", Code: "200", Gross: "145000.00"}
	sign(&n, "signature-test")
	if !n.signed("signature-test") || n.signed("different-key") {
		t.Fatal("signature verification")
	}
	n.Gross = "1.00"
	if n.signed("signature-test") {
		t.Fatal("amount must be signed")
	}
}
func TestProviderStates(t *testing.T) {
	for _, v := range []struct{ status, code, fraud, want string }{{"capture", "200", "accept", "paid"}, {"capture", "200", "challenge", "pending"}, {"settlement", "200", "", "paid"}, {"settlement", "200", "deny", "pending"}, {"settlement", "201", "accept", "pending"}, {"pending", "201", "", "pending"}, {"expire", "407", "", "expired"}, {"cancel", "202", "", "cancelled"}, {"refund", "200", "", "refunded"}, {"partial_refund", "200", "", "partial_refund"}} {
		if got := (notice{Status: v.status, Code: v.code, Fraud: v.fraud}).state(); got != v.want {
			t.Errorf("%v => %s", v, got)
		}
	}
}
func TestRuntimeConfiguration(t *testing.T) {
	for _, v := range []struct {
		mode, origin, key, sig string
		valid                  bool
	}{{"demo", "http://localhost:8080", "", "", true}, {"demo", "https://example.test", "", "", false}, {"sandbox", "http://localhost:8080", "a", "", false}, {"sandbox", "http://localhost:8080", "a", "b", true}, {"production", "http://localhost:8080", "a", "b", false}, {"production", "https://market.example.test", "a", "b", true}} {
		t.Setenv("PAYMENT_MODE", v.mode)
		t.Setenv("APP_BASE_URL", v.origin)
		t.Setenv("MIDTRANS_SERVER_KEY", v.key)
		t.Setenv("MIDTRANS_SIGNATURE_KEY", v.sig)
		_, e := configFromEnv()
		if (e == nil) != v.valid {
			t.Errorf("%s %s: %v", v.mode, v.origin, e)
		}
	}
	a := app{cfg: config{snap: "https://app.sandbox.midtrans.com"}}
	if !a.validRedirect("https://app.sandbox.midtrans.com/snap/v3/redirection/id") || a.validRedirect("https://example.test/snap/v3/redirection/id") || a.validRedirect("http://app.sandbox.midtrans.com/snap/id") {
		t.Fatal("redirect validation")
	}
}
