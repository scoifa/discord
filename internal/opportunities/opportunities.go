package opportunities

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	DefaultMaxAgeDays = 30
	dateLayout        = "2006-01-02"
)

type Entry struct {
	Title     string   `yaml:"title"`
	Organizer string   `yaml:"organizer,omitempty"`
	Location  string   `yaml:"location,omitempty"`
	Remote    bool     `yaml:"remote,omitempty"`
	Deadline  string   `yaml:"deadline,omitempty"`
	URL       string   `yaml:"url"`
	Tags      []string `yaml:"tags,omitempty"`
}

type Catalog struct {
	UpdatedAt   string  `yaml:"updated_at,omitempty"`
	MaxAgeDays  int     `yaml:"max_age_days,omitempty"`
	Internships []Entry `yaml:"internships"`
	Hackathons  []Entry `yaml:"hackathons"`
}

type Result struct {
	Entries   []Entry
	Stale     bool
	StaleNote string
}

func Decode(r io.Reader) (*Catalog, error) {
	var out Catalog
	decoder := yaml.NewDecoder(io.LimitReader(r, 1<<20))
	decoder.KnownFields(true)
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("expected one opportunities catalog document")
	}
	if out.UpdatedAt != "" {
		if _, err := time.Parse(dateLayout, out.UpdatedAt); err != nil {
			return nil, fmt.Errorf("invalid updated_at date %q (expected YYYY-MM-DD)", out.UpdatedAt)
		}
	}
	if out.MaxAgeDays < 0 || out.MaxAgeDays > 365 {
		return nil, fmt.Errorf("max_age_days must be between 0 and 365")
	}
	for _, group := range []struct {
		name    string
		entries []Entry
	}{
		{"internships", out.Internships},
		{"hackathons", out.Hackathons},
	} {
		for _, entry := range group.entries {
			if err := validateEntry(group.name, entry); err != nil {
				return nil, err
			}
		}
	}
	return &out, nil
}

func validateEntry(group string, entry Entry) error {
	u, err := url.Parse(entry.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(entry.URL, "<>") || len(entry.URL) > 240 ||
		strings.TrimSpace(entry.Title) == "" || len([]rune(entry.Title)) > 100 ||
		len([]rune(entry.Organizer)) > 80 || len([]rune(entry.Location)) > 80 {
		return fmt.Errorf("invalid %s entry %q", group, entry.Title)
	}
	if entry.Deadline != "" {
		if _, err := time.Parse(dateLayout, entry.Deadline); err != nil {
			return fmt.Errorf("invalid deadline %q on %s entry %q (expected YYYY-MM-DD)", entry.Deadline, group, entry.Title)
		}
	}
	return nil
}

// Search filters reviewed opportunities for one category, hiding expired
// listings by default and sorting known deadlines by the soonest closing date.
func (c *Catalog) Search(category, topic, location string, remoteOnly bool, now time.Time) Result {
	if c == nil {
		return Result{Stale: true, StaleNote: "The opportunities catalog is currently unavailable. Ask an organizer to check the reviewed listing file."}
	}
	var source []Entry
	switch category {
	case "internships":
		source = c.Internships
	case "hackathons":
		source = c.Hackathons
	default:
		return Result{}
	}

	var res Result
	maxAge := c.MaxAgeDays
	if maxAge == 0 {
		maxAge = DefaultMaxAgeDays
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if c.UpdatedAt == "" {
		res.Stale = true
		res.StaleNote = "Note: this opportunities catalog has no review timestamp and may be stale."
	} else if updated, err := time.Parse(dateLayout, c.UpdatedAt); err == nil && today.Sub(updated) > time.Duration(maxAge)*24*time.Hour {
		res.Stale = true
		res.StaleNote = fmt.Sprintf("Note: this opportunities catalog was last reviewed on %s and may be stale.", c.UpdatedAt)
	}

	topicTerms := strings.Fields(strings.ToLower(topic))
	locQuery := strings.ToLower(strings.TrimSpace(location))

	type scored struct {
		entry       Entry
		hasDeadline bool
		deadline    time.Time
		index       int
	}
	var matched []scored
	for idx, entry := range source {
		var deadline time.Time
		hasDeadline := entry.Deadline != ""
		if hasDeadline {
			parsed, err := time.Parse(dateLayout, entry.Deadline)
			if err != nil || parsed.Before(today) {
				continue
			}
			deadline = parsed
		}
		if remoteOnly && !entry.Remote {
			continue
		}
		if locQuery != "" {
			locText := strings.ToLower(entry.Location)
			if entry.Remote {
				locText += " remote"
			}
			if !strings.Contains(locText, locQuery) {
				continue
			}
		}
		if len(topicTerms) > 0 {
			haystack := strings.ToLower(entry.Title + " " + entry.Organizer + " " + strings.Join(entry.Tags, " "))
			if slices.ContainsFunc(topicTerms, func(term string) bool { return !strings.Contains(haystack, term) }) {
				continue
			}
		}
		matched = append(matched, scored{entry: entry, hasDeadline: hasDeadline, deadline: deadline, index: idx})
	}

	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].hasDeadline != matched[j].hasDeadline {
			return matched[i].hasDeadline
		}
		if matched[i].hasDeadline && !matched[i].deadline.Equal(matched[j].deadline) {
			return matched[i].deadline.Before(matched[j].deadline)
		}
		return matched[i].index < matched[j].index
	})

	res.Entries = make([]Entry, len(matched))
	for i, m := range matched {
		res.Entries[i] = m.entry
	}
	return res
}
