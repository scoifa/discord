package main

import (
	"bytes"
	"encoding/json"
	"github.com/scoifa/discord/internal/buildinfo"
	"runtime"
	"testing"
)

func TestOfflineVersionWithoutConfiguration(t *testing.T) {
	t.Setenv("SCOIFA_BOT_TOKEN", "")
	t.Setenv("SCOIFA_BOT_TOKEN_FILE", "/nonexistent/credential")
	t.Setenv("SCOIFA_PROVISION_TOKEN", "")
	for _, arg := range []string{"version", "--version"} {
		var out bytes.Buffer
		if err := execute(t.Context(), []string{arg}, &out); err != nil {
			t.Fatal(err)
		}
		var report buildinfo.Report
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Tool != "scoifa-bot" || report.Version == "" || report.Revision == "" || report.GoVersion != runtime.Version() || report.OS != runtime.GOOS || report.Architecture != runtime.GOARCH {
			t.Fatalf("incomplete version report: %+v", report)
		}
	}
}
