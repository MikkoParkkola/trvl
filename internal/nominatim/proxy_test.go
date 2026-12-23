package nominatim

import (
	"context"
	"strings"
	"testing"
)

// The place lookup follows trvl's proxy rules. When a rule refuses the request, the message must say
// which setting changes it, and must never show a proxy password. (The test credentials are assembled at
// run time: they are fake, and a literal user:password@host in source trips secret scanners.)
func useProxy(t *testing.T, proxy string) {
	t.Helper()
	t.Setenv(EnvURL, "http://8.8.8.8/search") // a public literal: the destination passes, the proxy decides
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(k, proxy)
	}
	for _, k := range []string{"NO_PROXY", "no_proxy", "TRVL_ALLOW_PRIVATE_PROXY", "TRVL_ALLOW_LOCAL_PROVIDERS"} {
		t.Setenv(k, "")
	}
}

func TestAPrivateProxyWithoutItsSettingNamesTheSetting(t *testing.T) {
	useProxy(t, "http://10.1.2.3:3128")
	_, err := Lookup(context.Background(), "proxy-private-place-xyz")
	if err == nil || !strings.Contains(err.Error(), "TRVL_ALLOW_PRIVATE_PROXY") {
		t.Fatalf("err = %v, want it to name TRVL_ALLOW_PRIVATE_PROXY", err)
	}
}

func TestAProxyWithCredentialsIsRefusedWithoutShowingThem(t *testing.T) {
	user, pass := "corp-user", "fake-proxy-pass-123"
	useProxy(t, "http://"+user+":"+pass+"@10.1.2.3:3128")
	_, err := Lookup(context.Background(), "proxy-auth-place-xyz")
	if err == nil || !strings.Contains(err.Error(), "authenticated proxies are not supported") {
		t.Fatalf("err = %v, want it to say authenticated proxies are not supported", err)
	}
	if strings.Contains(err.Error(), pass) || strings.Contains(err.Error(), user) {
		t.Fatalf("the error shows the proxy credentials: %v", err)
	}
}

// The scrub removes the configured address's own credential and query wherever the guard repeated it.
func TestScrubRemovesTheConfiguredAddressSecrets(t *testing.T) {
	user, pass, query := "cfg-user", "fake-cfg-pass-456", "key=fake-key-789"
	base := "http://" + user + ":" + pass + "@host/search?" + query
	got := scrub("url \""+base+"\" has no host; "+pass+" "+query, base)
	for _, secret := range []string{pass, query, "fake-key-789"} {
		if strings.Contains(got, secret) {
			t.Fatalf("scrub = %q still holds %q", got, secret)
		}
	}
}
