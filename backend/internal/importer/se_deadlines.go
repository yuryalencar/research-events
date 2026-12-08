package importer

import (
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	seConferencesFile = "_data/conferences.yml"
	seTypesFile       = "_data/types.yml"
)

// SEDeadlines is the se-deadlines Source. Repo and branch are configurable so
// tests (and dry runs) can point at a local fixture repository.
type SEDeadlines struct{ repo, branch string }

func NewSEDeadlines(repo, branch string) SEDeadlines { return SEDeadlines{repo: repo, branch: branch} }

func (SEDeadlines) Key() string          { return "se-deadlines" }
func (s SEDeadlines) RepoURL() string    { return s.repo }
func (s SEDeadlines) Branch() string     { return s.branch }
func (SEDeadlines) TopicSlugs() []string { return []string{"software-engineering"} }
func (SEDeadlines) DataFiles() []string  { return []string{seConferencesFile, seTypesFile} }

type seType struct {
	Tag  string `yaml:"tag"`
	Name string `yaml:"name"`
}

type seConference struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Year        int      `yaml:"year"`
	Link        string   `yaml:"link"`
	Date        string   `yaml:"date"`
	Place       string   `yaml:"place"`
	Note        string   `yaml:"note"`
	Tags        []string `yaml:"tags"`
	Deadline    []string `yaml:"deadline"`
}

// Parse maps upstream rows to Records. Each row is decoded on its own, so one
// malformed row is reported and the rest still import.
func (SEDeadlines) Parse(files map[string][]byte) ([]RecordResult, error) {
	var types []seType
	if err := yaml.Unmarshal(files[seTypesFile], &types); err != nil {
		return nil, fmt.Errorf("parse %s: %w", seTypesFile, err)
	}
	kindByTag := make(map[string]string, len(types))
	for _, t := range types {
		kindByTag[t.Tag] = strings.ToLower(t.Name)
	}

	var rows []yaml.Node
	if err := yaml.Unmarshal(files[seConferencesFile], &rows); err != nil {
		return nil, fmt.Errorf("parse %s: %w", seConferencesFile, err)
	}

	results := make([]RecordResult, 0, len(rows))
	for i := range rows {
		var c seConference
		if err := rows[i].Decode(&c); err != nil {
			results = append(results, RecordResult{Name: fmt.Sprintf("row %d", i+1), Err: err})
			continue
		}
		results = append(results, mapConference(c, kindByTag))
	}
	return results, nil
}

// mapConference is pure: one upstream row in, one RecordResult out.
func mapConference(c seConference, kindByTag map[string]string) RecordResult {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return RecordResult{Name: "(unnamed)", Err: fmt.Errorf("missing name")}
	}
	isConference := false
	for _, tag := range c.Tags {
		if kindByTag[tag] == "conference" {
			isConference = true
		}
	}
	if !isConference {
		return RecordResult{Name: name, Skipped: "not a conference (journals and workshops are out of scope)"}
	}
	return RecordResult{Name: name, Record: &Record{
		// se-deadlines rows have no id: name, year and website together identify one.
		SourceKey:  fmt.Sprintf("%s|%d|%s", strings.ToLower(name), c.Year, canonicalURL(c.Link)),
		Name:       name,
		FullName:   strings.TrimSpace(c.Description),
		Year:       c.Year,
		WebsiteURL: c.Link,
		Date:       strings.TrimSpace(c.Date),
		Place:      strings.TrimSpace(c.Place),
		Note:       strings.TrimSpace(c.Note),
		Deadlines:  c.Deadline,
	}}
}

// validHTTPURL reports whether s is an absolute http(s) URL.
func validHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
