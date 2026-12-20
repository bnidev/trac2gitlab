package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQuoteEnvRoundTrip(t *testing.T) {
	for _, v := range []string{"plain", "a b", " lead", "trail ", `"quoted"`, `'quoted'`, `"start`, `end'`, `"`, `''`, "#hash", "a#b=c", `back\slash"x`, "ümläut"} {
		path := filepath.Join(t.TempDir(), ".env")
		if err := os.WriteFile(path, []byte("K="+QuoteEnv(v)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := readDotEnv(path)["K"]; got != v {
			t.Errorf("wrote %q, read %q", v, got)
		}
	}
}
