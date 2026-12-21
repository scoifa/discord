// Package buildinfo reports offline build provenance without reading configuration.
package buildinfo

import (
	"encoding/json"
	"io"
	"runtime"
	"runtime/debug"
)

// Revision can be supplied by packaging with -ldflags -X.
var Revision string

type Report struct {
	Tool         string `json:"tool"`
	Version      string `json:"version"`
	Revision     string `json:"revision"`
	Modified     bool   `json:"modified"`
	GoVersion    string `json:"goVersion"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

func Write(out io.Writer, tool string) error {
	report := Report{Tool: tool, Version: "dev", Revision: "unknown", GoVersion: runtime.Version(), OS: runtime.GOOS, Architecture: runtime.GOARCH}
	if info, ok := debug.ReadBuildInfo(); ok {
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			report.Version = info.Main.Version
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				report.Revision = setting.Value
			case "vcs.modified":
				report.Modified = setting.Value == "true"
			}
		}
	}
	if Revision != "" {
		report.Revision = Revision
	}
	return json.NewEncoder(out).Encode(report)
}
