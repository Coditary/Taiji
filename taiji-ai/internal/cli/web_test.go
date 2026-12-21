package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteLANPairingQRPointsToLoginNotAutoPair(t *testing.T) {
	var buf bytes.Buffer
	writeLANPairing(&buf, "192.168.1.42", "7331", "SECRETPAIR99", false)
	out := buf.String()

	wantURL := "http://192.168.1.42:7331/"
	if !strings.Contains(out, wantURL) {
		t.Fatalf("expected output to contain login URL %q, got:\n%s", wantURL, out)
	}
	if strings.Contains(out, "/pair?code=") {
		t.Fatalf("QR output must not embed auto-pair admin URL /pair?code=, got:\n%s", out)
	}
	if got := lanLoginURL("192.168.1.42", "7331"); got != wantURL {
		t.Fatalf("lanLoginURL=%q want %q", got, wantURL)
	}
}
