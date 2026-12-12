package consent

import "testing"

// MIK-11198: TRVL_HEADLESS stands in for the two browser opt-outs. Each is
// proven alone: the other is explicitly off, so only the one left unset can
// be what declines.
func TestHeadlessImpliesTheBrowserOptOuts(t *testing.T) {
	t.Setenv("TRVL_HEADLESS", "1")
	t.Setenv(Tier2LegacyEnv, "")

	t.Setenv(CookiesEnv, "0")
	t.Setenv(Tier2Env, "0")
	if CookiesDeclined() || Tier2Declined() {
		t.Fatal("with both settings explicitly off, nothing may be declined")
	}

	t.Setenv(CookiesEnv, "")
	t.Setenv(Tier2Env, "0")
	if !CookiesDeclined() {
		t.Errorf("TRVL_HEADLESS=1 does not imply %s", CookiesEnv)
	}
	if Tier2Declined() {
		t.Errorf("%s=0 must still win over TRVL_HEADLESS", Tier2Env)
	}

	t.Setenv(CookiesEnv, "0")
	t.Setenv(Tier2Env, "")
	if !Tier2Declined() {
		t.Errorf("TRVL_HEADLESS=1 does not imply %s", Tier2Env)
	}
	if CookiesDeclined() {
		t.Errorf("%s=0 must still win over TRVL_HEADLESS", CookiesEnv)
	}
}
