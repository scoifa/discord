package opportunities

import (
	"strings"
	"testing"
	"time"
)

const sampleYAML = `
updated_at: "2026-12-20"
max_age_days: 14
internships:
  - title: "Systems Engineering Summer Intern"
    organizer: "Example Open Infra Lab"
    location: "Bengaluru"
    remote: false
    deadline: "2027-01-15"
    url: "https://example.org/internships/systems"
    tags: ["linux", "go", "networking"]
  - title: "Expired Role"
    organizer: "Past Corp"
    location: "Remote"
    remote: true
    deadline: "2026-12-10"
    url: "https://example.org/internships/expired"
    tags: ["go"]
  - title: "Rolling Open Source Fellowship"
    organizer: "Example Foundation"
    remote: true
    url: "https://example.org/internships/fellowship"
    tags: ["go", "nix"]
  - title: "Kernel & Security Intern"
    organizer: "Example Security Group"
    location: "Hybrid - Pune"
    remote: true
    deadline: "2026-12-25"
    url: "https://example.org/internships/kernel"
    tags: ["linux", "security"]
hackathons:
  - title: "Campus Systems Hack 2027"
    organizer: "Student Computing Collective"
    location: "Online"
    remote: true
    deadline: "2027-02-01"
    url: "https://example.org/hackathons/systems-2027"
    tags: ["systems", "cli"]
`

func TestDecodeAndSearchSortingDeadlinesAndFilters(t *testing.T) {
	cat, err := Decode(strings.NewReader(sampleYAML))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	res := cat.Search("internships", "", "", false, now)
	if res.Stale {
		t.Fatalf("expected fresh catalog, got stale note: %q", res.StaleNote)
	}
	// Expired Role (2026-12-10) hidden; boundary date 2026-12-25 included first,
	// then 2027-01-15, then unknown deadline last.
	if len(res.Entries) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(res.Entries), res.Entries)
	}
	if res.Entries[0].Title != "Kernel & Security Intern" ||
		res.Entries[1].Title != "Systems Engineering Summer Intern" ||
		res.Entries[2].Title != "Rolling Open Source Fellowship" {
		t.Fatalf("unexpected deadline sort order: %+v", res.Entries)
	}

	// Filter by topic + remote
	remoteGo := cat.Search("internships", "go", "", true, now)
	if len(remoteGo.Entries) != 1 || remoteGo.Entries[0].Title != "Rolling Open Source Fellowship" {
		t.Fatalf("unexpected remote+go filter result: %+v", remoteGo.Entries)
	}

	// Filter by location
	pune := cat.Search("internships", "", "pune", false, now)
	if len(pune.Entries) != 1 || pune.Entries[0].Title != "Kernel & Security Intern" {
		t.Fatalf("unexpected location filter result: %+v", pune.Entries)
	}

	// Hackathons category
	hacks := cat.Search("hackathons", "systems", "online", true, now)
	if len(hacks.Entries) != 1 || hacks.Entries[0].Title != "Campus Systems Hack 2027" {
		t.Fatalf("unexpected hackathon search result: %+v", hacks.Entries)
	}
}

func TestStaleAndNilCatalogReportExplicitNotice(t *testing.T) {
	cat, err := Decode(strings.NewReader(sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	future := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	res := cat.Search("internships", "", "", false, future)
	if !res.Stale || !strings.Contains(res.StaleNote, "2026-12-20") {
		t.Fatalf("expected stale notice, got %+v", res)
	}

	var nilCat *Catalog
	nilRes := nilCat.Search("hackathons", "", "", false, future)
	if !nilRes.Stale || nilRes.StaleNote == "" {
		t.Fatalf("expected unavailable notice for nil catalog, got %+v", nilRes)
	}
}

func TestDecodeRejectsUnsafeOrMalformedEntries(t *testing.T) {
	for _, bad := range []string{
		`internships: [{title: "Bad Scheme", url: "http://example.org/x"}]`,
		`internships: [{title: "Bad Date", url: "https://example.org/x", deadline: "15-01-2027"}]`,
		`updated_at: "not-a-date"`,
	} {
		if _, err := Decode(strings.NewReader(bad)); err == nil {
			t.Errorf("expected Decode to reject %q", bad)
		}
	}
}
