package okf

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// v03Bundles are the sample bundles of the OKF repository at the commit that
// testdata/SPEC.md comes from. See testdata/v0.3/ATTRIBUTION.
var v03Bundles = []string{"acme_retail", "crypto_bitcoin", "ga4", "stackoverflow"}

func openV03(t *testing.T, name string) *Bundle {
	t.Helper()
	b, err := Open(filepath.Join("testdata", "v0.3", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestV03GoldenBundlesLintClean(t *testing.T) {
	for _, name := range v03Bundles {
		t.Run(name, func(t *testing.T) {
			b := openV03(t, name)
			if b.Version != "0.3" {
				t.Errorf("Version = %q, want 0.3", b.Version)
			}
			if len(b.Concepts) == 0 {
				t.Fatal("no concepts")
			}
			// The upstream bundles are the reference: no errors and, in
			// strict mode, no warnings either.
			if issues := Lint(b); len(issues) != 0 {
				t.Errorf("Lint reported issues:\n%s", render(issues))
			}
		})
	}
}

// TestV03GoldenRoundTripIsByteIdentical writes every concept and the root
// index of the upstream bundles back without an edit and requires the same
// bytes (§4: a producer SHOULD NOT re-serialize values it did not change).
func TestV03GoldenRoundTripIsByteIdentical(t *testing.T) {
	for _, name := range v03Bundles {
		t.Run(name, func(t *testing.T) {
			src := filepath.Join("testdata", "v0.3", name)
			b := openV03(t, name)
			for _, id := range b.IDs() {
				want, err := os.ReadFile(filepath.Join(src, string(id)+".md"))
				if err != nil {
					t.Fatal(err)
				}
				got, err := b.Concepts[id].render()
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Errorf("%s: round-trip changed the file", id)
				}
			}
		})
	}
}

func TestV03AcmeTrustAndLifecycle(t *testing.T) {
	b := openV03(t, "acme_retail")
	now := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	// Expected values read by hand from the frontmatter of each file.
	tests := []struct {
		id      ConceptID
		tier    Tier
		stale   bool
		current ConceptID
		attest  bool
	}{
		// generated.at equals verified.at: an event at the same instant is current.
		{"metrics/gross-margin-legacy", HumanReviewed, false, "metrics/gross-margin", false},
		{"metrics/gross-margin", HumanReviewed, false, "metrics/gross-margin", false},
		{"metrics/revenue", HumanReviewed, false, "metrics/revenue", false},
		{"computations/revenue-ytd", HumanReviewed, false, "computations/revenue-ytd", true},
		{"computations/gross-margin-period", HumanReviewed, false, "computations/gross-margin-period", true},
		{"policies/margin-standard", HumanReviewed, false, "policies/margin-standard", false},
		{"skills/run-on-bq", Unverified, false, "skills/run-on-bq", false},
		{"tables/orders", HumanReviewed, false, "tables/orders", false},
	}
	for _, tt := range tests {
		c := b.Concepts[tt.id]
		if c == nil {
			t.Errorf("%s: missing", tt.id)
			continue
		}
		if got := c.Trust(); got != tt.tier {
			t.Errorf("%s: Trust = %v, want %v", tt.id, got, tt.tier)
		}
		if got := c.Stale(now); got != tt.stale {
			t.Errorf("%s: Stale = %v, want %v", tt.id, got, tt.stale)
		}
		if got, _ := b.Current(tt.id); got != tt.current {
			t.Errorf("%s: Current = %q, want %q", tt.id, got, tt.current)
		}
		if got := b.Attestable(tt.id); got != tt.attest {
			t.Errorf("%s: Attestable = %v, want %v", tt.id, got, tt.attest)
		}
	}
	if !b.Concepts["metrics/gross-margin"].Stale(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Error("gross-margin not stale at its stale_after instant (§5.5: now >= stale_after)")
	}
	// superseded_by and sources[].resource are path fields, so they are edges.
	if e := b.Edges("metrics/gross-margin-legacy"); !slices.Contains(e, "metrics/gross-margin") {
		t.Errorf("Edges(gross-margin-legacy) = %v, want superseded_by edge to metrics/gross-margin", e)
	}
	if e := b.Edges("metrics/gross-margin"); !slices.Contains(e, "policies/margin-standard") {
		t.Errorf("Edges(gross-margin) = %v, want sources edge to policies/margin-standard", e)
	}
	rf := b.Index()
	if rf.Title() != "Acme Retail" || rf.OKFVersion() != "0.3" || !strings.HasPrefix(rf.Description(), "Tables, metrics") {
		t.Errorf("root index metadata = %q %q %q", rf.OKFVersion(), rf.Title(), rf.Description())
	}
}

// appendixA builds the Appendix A bundle from the code blocks in
// testdata/SPEC.md: each block follows a line that starts with its
// backquoted file name.
func appendixA(t *testing.T) fstest.MapFS {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "SPEC.md"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fsys := fstest.MapFS{}
	in, name, fence := false, "", ""
	var buf strings.Builder
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "## Appendix A"):
			in = true
		case strings.HasPrefix(line, "## Appendix B"):
			in = false
		case !in:
		case fence != "":
			if line == fence {
				fsys[name] = &fstest.MapFile{Data: []byte(buf.String())}
				name, fence = "", ""
				buf.Reset()
				continue
			}
			buf.WriteString(line + "\n")
		case strings.HasPrefix(line, "`") && strings.Contains(line[1:], ".md`"):
			name = line[1 : strings.Index(line[1:], "`")+1]
		case name != "" && strings.HasPrefix(line, "```"):
			fence = strings.TrimRight(line, "abcdefghijklmnopqrstuvwxyz")
		}
	}
	if len(fsys) != 4 {
		t.Fatalf("extracted %d Appendix A files, want 4: %v", len(fsys), fsys)
	}
	return fsys
}

// TestV03AppendixA checks the result table at the end of Appendix A.
func TestV03AppendixA(t *testing.T) {
	b, err := OpenFS(appendixA(t))
	if err != nil {
		t.Fatal(err)
	}
	if !Conformant(Lint(b)) {
		t.Fatalf("Appendix A bundle not conformant:\n%s", render(Lint(b)))
	}
	// "A consumer that reads this bundle on or after 2026-06-15 and before
	// 2026-12-31 gets these results."
	now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		id     ConceptID
		tier   Tier
		fresh  bool
		attest bool
	}{
		{"metrics/income-statement", HumanReviewed, true, false},
		{"computations/revenue", HumanReviewed, true, true},
		{"computations/profit", MachineConfirmed, false, true},
	}
	for _, tt := range tests {
		c := b.Concepts[tt.id]
		if c == nil {
			t.Fatalf("%s missing; have %v", tt.id, b.IDs())
		}
		if got := c.Trust(); got != tt.tier {
			t.Errorf("%s: Trust = %v, want %v", tt.id, got, tt.tier)
		}
		if got := !c.Stale(now); got != tt.fresh {
			t.Errorf("%s: fresh = %v, want %v", tt.id, got, tt.fresh)
		}
		if got := b.Attestable(tt.id); got != tt.attest {
			t.Errorf("%s: Attestable = %v, want %v", tt.id, got, tt.attest)
		}
	}
	if b.Index().License() != "CC-BY-4.0" {
		t.Errorf("License = %q, want CC-BY-4.0", b.Index().License())
	}
}

func TestTrustTier(t *testing.T) {
	tests := []struct {
		name string
		fm   string
		want Tier
	}{
		{"no trust frontmatter", "", Unverified},
		{"human after generation", "generated: {by: a/1, at: \"2026-06-01T00:00:00Z\"}\nverified: [{by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}]", HumanReviewed},
		{"human at generation instant", "generated: {by: a/1, at: \"2026-06-01T00:00:00Z\"}\nverified: [{by: \"human:x\", at: \"2026-06-01T00:00:00Z\"}]", HumanReviewed},
		// §5.3: an agent rewrite after a human review drops the tier.
		{"human before generation", "generated: {by: a/1, at: \"2026-06-03T00:00:00Z\"}\nverified: [{by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}]", Unverified},
		{"stale human, current process", "generated: {by: a/1, at: \"2026-06-03T00:00:00Z\"}\nverified:\n  - {by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}\n  - {by: \"process:nightly\", at: \"2026-06-04T00:00:00Z\"}", MachineConfirmed},
		{"no generated: every event current", "verified: [{by: \"human:x\", at: \"2020-01-01\"}]", HumanReviewed},
		{"generated without by is ignored", "generated: {at: \"2026-06-03T00:00:00Z\"}\nverified: [{by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}]", HumanReviewed},
		{"generated without at", "generated: {by: a/1}\nverified: [{by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}]", HumanReviewed},
		{"bad generated.at: nothing current", "generated: {by: a/1, at: \"June 3\"}\nverified: [{by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}]", Unverified},
		{"bare mapping is a list of one", "verified: {by: \"human:x\", at: \"2026-06-02T00:00:00Z\"}", HumanReviewed},
		{"event without at is ignored", "verified: [{by: \"human:x\"}]", Unverified},
		{"event without by is ignored", "verified: [{at: \"2026-06-02T00:00:00Z\"}]", Unverified},
		{"offset-less date-time is invalid", "verified: [{by: \"human:x\", at: \"2026-06-02T00:00:00\"}]", Unverified},
		{"date only is start of day UTC", "generated: {by: a/1, at: \"2026-06-02T00:00:00Z\"}\nverified: [{by: \"human:x\", at: \"2026-06-02\"}]", HumanReviewed},
		{"date only before same-day generation", "generated: {by: a/1, at: \"2026-06-02T00:00:01Z\"}\nverified: [{by: \"human:x\", at: \"2026-06-02\"}]", Unverified},
		{"YAML-native timestamp", "generated: {by: a/1, at: 2026-06-01T00:00:00Z}\nverified: [{by: \"human:x\", at: 2026-06-02T00:00:00Z}]", HumanReviewed},
		{"offset honored", "generated: {by: a/1, at: \"2026-06-02T01:00:00+02:00\"}\nverified: [{by: \"human:x\", at: \"2026-06-01T23:30:00Z\"}]", HumanReviewed},
		{"team is not human", "verified: [{by: \"team:fpa\", at: \"2026-06-02T00:00:00Z\"}]", MachineConfirmed},
		{"unknown scheme is not human", "verified: [{by: \"robot:r2\", at: \"2026-06-02T00:00:00Z\"}]", MachineConfirmed},
		{"producer/version is not human", "verified: [{by: human/1, at: \"2026-06-02T00:00:00Z\"}]", MachineConfirmed},
		{"null verified is absent", "verified: null", Unverified},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := ParseConcept("x", strings.NewReader("---\ntype: T\n"+tt.fm+"\n---\n"))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.Trust(); got != tt.want {
				t.Errorf("Trust = %v, want %v; events %+v", got, tt.want, c.Verifications())
			}
		})
	}
}

func TestActor(t *testing.T) {
	tests := []struct {
		actor  Actor
		valid  bool
		human  bool
		scheme string
	}{
		{"human:ahormati", true, true, "human"},
		{"human:jsmith@acme", true, true, "human"},
		{"team:finance-fpa", true, false, "team"},
		{"process:finance-nightly", true, false, "process"},
		{"reference_agent/gemini-2.5-pro", true, false, ""},
		{"x-acme:bot", true, false, "x-acme"},
		{"human:", false, false, ""},
		{"ahormati", false, false, ""},
		{"/1.0", false, false, ""},
		{"1http:x", false, false, ""},
	}
	for _, tt := range tests {
		if got := tt.actor.Valid(); got != tt.valid {
			t.Errorf("%q.Valid() = %v, want %v", tt.actor, got, tt.valid)
		}
		if got := tt.actor.Human(); got != tt.human {
			t.Errorf("%q.Human() = %v, want %v", tt.actor, got, tt.human)
		}
		if got := tt.actor.Scheme(); got != tt.scheme {
			t.Errorf("%q.Scheme() = %q, want %q", tt.actor, got, tt.scheme)
		}
	}
}

func TestParseTimestamp(t *testing.T) {
	tests := []struct {
		in   string
		want string // RFC 3339 in UTC, or "" for invalid
	}{
		{"2026-06-30T14:00:00Z", "2026-06-30T14:00:00Z"},
		{"2026-06-30T14:00:00.5Z", "2026-06-30T14:00:00Z"},
		{"2026-06-30T16:00:00+02:00", "2026-06-30T14:00:00Z"},
		{"2026-06-30", "2026-06-30T00:00:00Z"},
		{"2026-06-30T14:00:00", ""},
		{"2026-06-30 14:00:00Z", ""},
		{"June 30, 2026", ""},
		{"", ""},
	}
	for _, tt := range tests {
		got, err := ParseTimestamp(tt.in)
		switch {
		case tt.want == "" && err == nil:
			t.Errorf("ParseTimestamp(%q) = %v, want error", tt.in, got)
		case tt.want != "" && err != nil:
			t.Errorf("ParseTimestamp(%q): %v", tt.in, err)
		case tt.want != "" && got.UTC().Truncate(time.Second).Format(time.RFC3339) != tt.want:
			t.Errorf("ParseTimestamp(%q) = %v, want %s", tt.in, got, tt.want)
		}
	}
}

func TestStale(t *testing.T) {
	now := time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		fm   string
		want bool
	}{
		{"", false},
		{"stale_after: \"2026-09-24T00:00:00Z\"", false},
		{"stale_after: \"2026-09-23T00:00:00Z\"", true}, // now >= stale_after
		{"stale_after: \"2026-09-22\"", true},
		{"stale_after: null", false},
		{"stale_after: \"\"", false},
		{"stale_after: \"next quarter\"", true}, // unparseable is never fresh
	}
	for _, tt := range tests {
		c, err := ParseConcept("x", strings.NewReader("---\ntype: T\n"+tt.fm+"\n---\n"))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Stale(now); got != tt.want {
			t.Errorf("%q: Stale = %v, want %v", tt.fm, got, tt.want)
		}
	}
}

func TestCurrentFollowsSupersededBy(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"a.md":       {Data: []byte("---\ntype: T\nstatus: deprecated\nsuperseded_by: b.md\n---\n")},
		"b.md":       {Data: []byte("---\ntype: T\nstatus: deprecated\nsuperseded_by: /sub/c.md\n---\n")},
		"sub/c.md":   {Data: []byte("---\ntype: T\n---\n")},
		"loop1.md":   {Data: []byte("---\ntype: T\nstatus: deprecated\nsuperseded_by: loop2.md\n---\n")},
		"loop2.md":   {Data: []byte("---\ntype: T\nstatus: deprecated\nsuperseded_by: loop1.md\n---\n")},
		"dead.md":    {Data: []byte("---\ntype: T\nstatus: deprecated\n---\n")},
		"broken.md":  {Data: []byte("---\ntype: T\nstatus: deprecated\nsuperseded_by: nowhere.md\n---\n")},
		"draft.md":   {Data: []byte("---\ntype: T\nstatus: draft\n---\n")},
		"odd.md":     {Data: []byte("---\ntype: T\nstatus: retired\n---\n")},
		"tostale.md": {Data: []byte("---\ntype: T\nstatus: deprecated\nsuperseded_by: draft.md\n---\n")},
		"ignored.md": {Data: []byte("---\ntype: T\nstatus: stable\nsuperseded_by: a.md\n---\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id   ConceptID
		want ConceptID
		ok   bool
	}{
		{"a", "sub/c", true},
		{"sub/c", "sub/c", true},
		{"loop1", "", false},
		{"dead", "", false},
		{"broken", "", false},
		{"draft", "", false},
		{"odd", "", false},
		{"tostale", "", false},
		{"ignored", "ignored", true}, // superseded_by means nothing unless deprecated
		{"missing", "", false},
	}
	for _, tt := range tests {
		got, ok := b.Current(tt.id)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Current(%q) = (%q, %v), want (%q, %v)", tt.id, got, ok, tt.want, tt.ok)
		}
	}
	if got := b.Concepts["odd"].Status(); got != "retired" {
		t.Errorf("Status = %q, want raw value retired", got)
	}
	if got := b.Concepts["sub/c"].Status(); got != StatusStable {
		t.Errorf("absent Status = %q, want stable", got)
	}
}

func TestResolveV03(t *testing.T) {
	tests := []struct {
		name   string
		from   ConceptID
		target string
		want   ConceptID
		ok     bool
	}{
		{"scheme is absolute", "a/b", "https://x.example/c.md", "", false},
		{"custom scheme", "a/b", "gs://bucket/c.md", "", false},
		{"network path", "a/b", "//host/c.md", "", false},
		{"root", "a/b", "/c/d.md", "c/d", true},
		{"relative to file dir", "a/b", "d.md", "a/d", true},
		{"dot relative", "a/b", "./d.md", "a/d", true},
		{"up", "a/b", "../d.md", "d", true},
		{"escapes root", "a/b", "../../d.md", "", false},
		{"root cannot climb", "a/b", "/../d.md", "d", true},
		{"percent-decoded", "a/b", "my%20concept.md", "a/my concept", true},
		{"fragment dropped", "a/b", "d.md#schema", "a/d", true},
		{"asset is not a concept", "a/b", "img.png", "", false},
		{"directory is not a concept", "a/b", "sub/", "", false},
		{"index is not a concept", "a/b", "sub/index.md", "", false},
		{"log is not a concept", "a/b", "/log.md", "", false},
		{"colon after slash is a path", "a/b", "./x:y.md", "a/x:y", true},
	}
	var b Bundle
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := b.Resolve(tt.from, tt.target)
			if ok != tt.ok || got != tt.want {
				t.Errorf("Resolve(%q, %q) = (%q, %v), want (%q, %v)", tt.from, tt.target, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestResolveIsCaseSensitive(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"tables/Orders.md": {Data: []byte("---\ntype: T\n---\n")},
		"a.md":             {Data: []byte("---\ntype: T\ntitle: A\n---\nSee [o](tables/orders.md).\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Resolve("a", "tables/orders.md"); got != "tables/orders" {
		t.Errorf("Resolve = %q, want the literal path tables/orders (no case folding)", got)
	}
	if !hasRule(Lint(b), "link-case", SeverityWarning) {
		t.Errorf("want link-case warning:\n%s", render(Lint(b)))
	}
}

// TestLinkCaseFindsSkippedFiles checks that a link differing only in case from
// a Markdown file that is not a concept (no type) is reported as link-case, not
// as a broken link.
func TestLinkCaseFindsSkippedFiles(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"notes/Draft.md": {Data: []byte("---\ntitle: Draft\n---\n")},
		"a.md":           {Data: []byte("---\ntype: T\ntitle: A\n---\nSee [d](notes/draft.md).\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	issues := Lint(b)
	if !hasRule(issues, "link-case", SeverityWarning) || hasRule(issues, "broken-link", SeverityWarning) {
		t.Errorf("want link-case and no broken-link:\n%s", render(issues))
	}
}

func TestResolvePathFallbackByVersion(t *testing.T) {
	files := func(version string) fstest.MapFS {
		fs := fstest.MapFS{
			"policies/p.md": {Data: []byte("---\ntype: T\n---\n")},
			"metrics/m.md":  {Data: []byte("---\ntype: T\n---\n")},
			"metrics/q.md":  {Data: []byte("---\ntype: T\n---\n")},
		}
		if version != "none" {
			fs["index.md"] = &fstest.MapFile{Data: []byte("---\nokf_version: \"" + version + "\"\n---\n")}
		}
		return fs
	}
	tests := []struct {
		version string
		value   string
		want    string
	}{
		// A v0.2-style bare path written from the bundle root.
		{"none", "policies/p.md", "policies/p.md"},
		{"0.1", "policies/p.md", "policies/p.md"},
		{"0.2", "policies/p.md", "policies/p.md"},
		{"0.3", "policies/p.md", "metrics/policies/p.md"},
		{"0.4", "policies/p.md", "metrics/policies/p.md"}, // unknown: current rules
		// The file-relative form wins when it exists, whatever the version.
		{"none", "q.md", "metrics/q.md"},
		{"0.3", "q.md", "metrics/q.md"},
		{"0.3", "/policies/p.md", "policies/p.md"},
		// A missing target stays file-relative.
		{"0.2", "nowhere.md", "metrics/nowhere.md"},
	}
	for _, tt := range tests {
		b, err := OpenFS(files(tt.version))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := b.ResolvePath("metrics/m", tt.value); got != tt.want {
			t.Errorf("version %s: ResolvePath(%q) = %q, want %q", tt.version, tt.value, got, tt.want)
		}
		// Links never fall back (§6.2 applies to path fields only).
		if got, _ := b.Resolve("metrics/m", tt.value); tt.value == "policies/p.md" && got != "metrics/policies/p" {
			t.Errorf("version %s: Resolve(%q) = %q, want no fallback", tt.version, tt.value, got)
		}
	}
}

func TestLegacyVersion(t *testing.T) {
	tests := []struct {
		v    string
		want bool
	}{
		{"", true}, {"0.1", true}, {"0.2", true}, {"0.3", false},
		{"0.10", false}, {"1.0", false}, {"v0.2", false}, {"garbage", false},
	}
	for _, tt := range tests {
		if got := legacyVersion(tt.v); got != tt.want {
			t.Errorf("legacyVersion(%q) = %v, want %v", tt.v, got, tt.want)
		}
	}
}

func TestCitationsAreLinksInV03(t *testing.T) {
	body := "---\ntype: T\n---\n# Citations\n\n* [paper](/p.md)\n"
	for _, tt := range []struct {
		index string
		want  int
	}{
		{"", 0},
		{"---\nokf_version: \"0.1\"\n---\n", 0},
		{"---\nokf_version: \"0.3\"\n---\n", 1},
	} {
		fs := fstest.MapFS{"a.md": {Data: []byte(body)}}
		if tt.index != "" {
			fs["index.md"] = &fstest.MapFile{Data: []byte(tt.index)}
		}
		b, err := OpenFS(fs)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(b.Links("a")); got != tt.want {
			t.Errorf("index %q: %d links, want %d", tt.index, got, tt.want)
		}
	}
}

func TestReferenceStyleLinks(t *testing.T) {
	body := "A [full][orders] link, a [collapsed][] one, and a [shortcut].\n" +
		"Not links: a footnote[^src], an ![image][pic], [undefined], and [inline](/i.md).\n\n" +
		"[orders]: /tables/orders.md\n" +
		"[Collapsed]: c.md \"title\"\n" +
		"[shortcut]: <s.md>\n" +
		"[pic]: /p.md\n" +
		"[^src]: A source.\n" +
		"```\n[shortcut]\n```\n"
	got := bodyLinkTargets(body, false)
	want := []string{"/tables/orders.md", "c.md", "s.md", "/i.md"}
	if !slices.Equal(got, want) {
		t.Errorf("bodyLinkTargets = %q, want %q", got, want)
	}
}

func TestBundleSkipsDotFilesAndNonConcepts(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"a.md":          {Data: []byte("---\ntype: T\n---\n")},
		".hidden.md":    {Data: []byte("---\ntype: T\n---\n")},
		".git/x.md":     {Data: []byte("---\ntype: T\n---\n")},
		"sub/.draft.md": {Data: []byte("---\ntype: T\n---\n")},
		"README.md":     {Data: []byte("# Readme\n")},
		"SKILL.md":      {Data: []byte("---\nname: s\n---\n")},
		"empty.md":      {Data: []byte("---\ntype: \"\"\n---\n")},
		"sub/index.md":  {Data: []byte("# Sub\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.IDs(); !slices.Equal(got, []ConceptID{"a"}) {
		t.Errorf("IDs = %v, want [a]", got)
	}
	if got := sortedKeys(b.Skipped); !slices.Equal(got, []string{"README.md", "SKILL.md", "empty.md"}) {
		t.Errorf("Skipped = %v", got)
	}
	issues := Lint(b)
	if !Conformant(issues) {
		t.Errorf("non-concept .md files made the bundle non-conformant:\n%s", render(issues))
	}
	for _, rule := range []string{"frontmatter-missing", "type-required"} {
		if !hasRule(issues, rule, SeverityWarning) {
			t.Errorf("missing %s warning:\n%s", rule, render(issues))
		}
	}
}

func TestOpenDoesNotFollowSymlinksOutOfRoot(t *testing.T) {
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"secret.md": "---\ntype: Secret\n---\n"})
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.md": "---\ntype: T\n---\n"})
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, "out.md")); err != nil {
		t.Skip("symlinks unsupported:", err)
	}
	if err := os.Symlink(filepath.Join(dir, "a.md"), filepath.Join(dir, "in.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "outdir")); err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.IDs(); !slices.Equal(got, []ConceptID{"a", "in"}) {
		t.Errorf("IDs = %v, want [a in]: a link out of the root must not be read", got)
	}
}

// TestEditPreservesExtensionKeys edits generated.at in a mapping that holds an
// extension key, and adds a verification, and checks that every key the edit
// did not touch survives byte-for-byte (§4.1: a producer that modifies a file
// MUST keep the keys it does not know).
func TestEditPreservesExtensionKeys(t *testing.T) {
	const src = "---\n" +
		"type: Metric\n" +
		"x-acme-owner: \"team:finance\" # who to ask\n" +
		"title: Revenue\n" +
		"generated:\n" +
		"  by: reference_agent/gemini-2.5-pro\n" +
		"  at: \"2026-06-20T14:00:00Z\"\n" +
		"  x-acme-run: { id: 42, region: us }\n" +
		"verified: { by: \"human:ahormati\", at: \"2026-06-25T09:00:00Z\", x-acme-ticket: FIN-1 }\n" +
		"sources:\n" +
		"  - id: rev-policy\n" +
		"    resource: https://wiki.acme/finance/revenue-recognition\n" +
		"    x-acme-confidence: high\n" +
		"x-acme-not:\n" +
		"  - term: \"revenue minus product cost\"\n" +
		"    why: legacy\n" +
		"---\n\n# Definition\nBody.\n"
	c, err := ParseConcept("metrics/revenue", strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if c.Trust() != HumanReviewed {
		t.Fatalf("before edit: Trust = %v, want human-reviewed", c.Trust())
	}
	// An agent rewrites the content: the human sign-off is no longer current.
	if err := c.SetGenerated("reference_agent/gemini-3", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if c.Trust() != Unverified {
		t.Errorf("after rewrite: Trust = %v, want unverified (§5.3)", c.Trust())
	}
	if err := c.AddVerification("process:nightly", time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if c.Trust() != MachineConfirmed {
		t.Errorf("after process check: Trust = %v, want machine-confirmed", c.Trust())
	}
	if n := len(c.Verifications()); n != 2 {
		t.Errorf("%d verification events, want 2 (old sign-off kept as history)", n)
	}
	out, err := c.render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"---\ntype: Metric\nx-acme-owner: \"team:finance\" # who to ask\ntitle: Revenue\n",
		"x-acme-run: {id: 42, region: us}",
		"x-acme-ticket: FIN-1",
		"sources:\n  - id: rev-policy\n    resource: https://wiki.acme/finance/revenue-recognition\n    x-acme-confidence: high\n",
		"x-acme-not:\n  - term: \"revenue minus product cost\"\n    why: legacy\n---\n\n# Definition\nBody.\n",
		"at: \"2026-07-01T00:00:00Z\"",
		"by: \"process:nightly\"",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Key order: the edit must not move keys.
	order := []string{"type:", "x-acme-owner:", "title:", "generated:", "verified:", "sources:", "x-acme-not:"}
	last := -1
	for _, k := range order {
		i := strings.Index(out, "\n"+k)
		if i <= last {
			t.Errorf("key %s out of order:\n%s", k, out)
		}
		last = i
	}
	// The written file reads back with the same values.
	c2, err := ParseConcept("metrics/revenue", strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if c2.Trust() != MachineConfirmed || c2.Frontmatter()["x-acme-owner"] != "team:finance" {
		t.Errorf("reparse: Trust = %v, x-acme-owner = %v", c2.Trust(), c2.Frontmatter()["x-acme-owner"])
	}
}

func TestUneditedConceptIsByteIdentical(t *testing.T) {
	for _, src := range []string{
		"---\ntype: T\ngenerated: { by: a/1, at: 2026-06-30T14:00:00Z }   \n# trailing comment\n---\nbody",
		"---\n---\nbody\n",
		"---\n\n---\n",
		"---\n- list\n---\n",
		"no frontmatter\n",
	} {
		c := readConcept("x", src, "")
		got, err := c.render()
		if err != nil {
			t.Fatal(err)
		}
		if got != src {
			t.Errorf("render(%q) = %q", src, got)
		}
	}
}

func TestWriteIndexFileKeepsRootFrontmatter(t *testing.T) {
	dir := t.TempDir()
	const fm = "---\nokf_version: \"0.2\"   # stays 0.2\ntitle: Acme\nlicense: CC-BY-4.0\nx-acme-owner: data\n---\n"
	writeFiles(t, dir, map[string]string{
		"index.md":    fm + "\n# Old body\n",
		"tables/o.md": "---\ntype: T\ndescription: d.\n---\n",
	})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteIndexFile(b, ""); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), fm) {
		t.Errorf("root frontmatter not kept (§8.1):\n%s", got)
	}
	if strings.Contains(string(got), "Old body") || !strings.Contains(string(got), "[tables](tables/)") {
		t.Errorf("body not regenerated:\n%s", got)
	}
}

func TestWriteIndexFileNewRootDeclaresV03(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.md": "---\ntype: T\n---\n"})
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteIndexFile(b, ""); err != nil {
		t.Fatal(err)
	}
	b2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b2.Version != "0.3" {
		t.Errorf("Version = %q, want 0.3", b2.Version)
	}
	if issues := versionIssues(b2); len(issues) != 0 {
		t.Errorf("generated okf_version draws warnings:\n%s", render(issues))
	}
}

// TestLintWarnings checks that each lenient case draws its warning, that the
// bundle stays conformant, and that a clean concept draws none.
func TestLintWarnings(t *testing.T) {
	tests := []struct {
		rule string
		fm   string
		body string
	}{
		{"empty-value", "description: null", ""},
		{"empty-value", "tags: []", ""},
		{"empty-value", "resource: \"\"", ""},
		{"not-a-list", "tags: sales, orders", ""},
		{"not-a-list", "sources: {resource: https://x.example}", ""},
		{"entry-missing-key", "generated: {at: \"2026-06-01T00:00:00Z\"}", ""},
		{"entry-missing-key", "verified: [{by: \"human:x\"}]", ""},
		{"entry-missing-key", "sources: [{title: no resource}]", ""},
		{"entry-missing-key", "parameters: [{name: year}]", ""},
		{"timestamp", "stale_after: soon", ""},
		{"timestamp", "generated: {by: a/1, at: \"2026-06-01T00:00:00\"}", ""},
		{"timestamp", "usage_window: {from: \"2026-06-01\", to: yesterday}", ""},
		{"timestamp", "sources: [{resource: r, last_modified: 2026/06/01}]", ""},
		{"actor", "generated: {by: someone}", ""},
		{"actor", "sources: [{resource: r, author: \"human:\"}]", ""},
		{"status-unknown", "status: retired", ""},
		{"superseded-by", "superseded_by: other.md", ""},
		{"superseded-by", "status: deprecated\nsuperseded_by: nowhere.md", ""},
		{"not-attestable", "type: Attested Computation\nattester: {resource: /a.py}", "# Computation\n```sql\nSELECT 1\n```\n"},
		{"not-attestable", "type: Attested Computation\nruntime: bigquery", "# Computation\n```sql\nSELECT 1\n```\n"},
		{"not-attestable", "type: Attested Computation\nruntime: bigquery\nattester: {resource: /a.py}", "# Computation\nNo code.\n# Notes\n```\nnot it\n```\n"},
		{"not-attestable", "type: Attested Computation\nruntime: bigquery\nattester: {resource: /a.py}\ncomputation: /missing.sql", ""},
		{"broken-link", "", "See [x](missing.md).\n"},
	}
	for _, tt := range tests {
		t.Run(tt.rule+"/"+tt.fm, func(t *testing.T) {
			fm := tt.fm
			if !strings.HasPrefix(fm, "type:") {
				fm = "type: T\n" + fm
			}
			b, err := OpenFS(fstest.MapFS{
				"index.md": {Data: []byte("---\nokf_version: \"0.3\"\n---\n")},
				"a.md":     {Data: []byte("---\ntitle: A\n" + fm + "\n---\n" + tt.body)},
			})
			if err != nil {
				t.Fatal(err)
			}
			issues := Lint(b)
			if !hasRule(issues, tt.rule, SeverityWarning) {
				t.Errorf("no %s warning:\n%s", tt.rule, render(issues))
			}
			if !Conformant(issues) {
				t.Errorf("lenient case made the bundle non-conformant:\n%s", render(issues))
			}
		})
	}

	clean := "---\ntitle: A\ntype: Attested Computation\nruntime: bigquery\nattester: {resource: /a.py}\n" +
		"generated: {by: a/1, at: \"2026-06-01T00:00:00Z\"}\nverified: {by: \"team:x\", at: \"2026-06-02\"}\n" +
		"sources: [{resource: \"all queries in project X\", author: \"team:y\", last_modified: \"2026-01-01\"}]\n" +
		"usage_window: {from: \"2026-06-01\", to: \"2026-06-30T00:00:00Z\"}\n" +
		"parameters: [{name: year, type: integer}]\nstatus: deprecated\nsuperseded_by: /b.md\nstale_after: \"2027-01-01\"\n" +
		"x-acme-owner: [any, shape]\n---\n### Computation ###\n~~~sql\nSELECT 1\n~~~\n"
	b, err := OpenFS(fstest.MapFS{
		"index.md": {Data: []byte("---\nokf_version: \"0.3\"\ntitle: T\nlicense: MIT\nx-acme: 1\n---\n")},
		"a.md":     {Data: []byte(clean)},
		"b.md":     {Data: []byte("---\ntype: T\ntitle: B\n---\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if issues := Lint(b); len(issues) != 0 {
		t.Errorf("clean bundle has issues:\n%s", render(issues))
	}
}

func TestLintIgnoresChangesToVersions(t *testing.T) {
	saved := slices.Clone(Versions)
	defer func() { copy(Versions, saved) }()
	Versions[0] = "9.9"

	b, err := OpenFS(fstest.MapFS{"index.md": {Data: []byte("---\nokf_version: \"9.9\"\n---\n")}})
	if err != nil {
		t.Fatal(err)
	}
	issues := versionIssues(b)
	if len(issues) != 1 || issues[0].Rule != "okf-version" || !strings.Contains(issues[0].Detail, strings.Join(saved, ", ")) {
		t.Errorf("unexpected version diagnostics: %v", issues)
	}
}

func TestLintVersionWarnings(t *testing.T) {
	tests := []struct {
		index string
		rule  string
	}{
		{"", "okf-version-missing"},
		{"---\ntitle: T\n---\n", "okf-version-missing"},
		{"---\nokf_version: 0.3\n---\n", "okf-version-unquoted"},
		{"---\nokf_version: \"9.9\"\n---\n", "okf-version"},
	}
	for _, tt := range tests {
		fs := fstest.MapFS{"a.md": {Data: []byte("---\ntype: T\ntitle: A\n---\n")}}
		if tt.index != "" {
			fs["index.md"] = &fstest.MapFile{Data: []byte(tt.index)}
		}
		b, err := OpenFS(fs)
		if err != nil {
			t.Fatal(err)
		}
		issues := Lint(b)
		if !hasRule(issues, tt.rule, SeverityWarning) || !Conformant(issues) {
			t.Errorf("index %q: want only a %s warning:\n%s", tt.index, tt.rule, render(issues))
		}
	}
	// An unquoted version is still read (§11.2: accept, warn).
	b, _ := OpenFS(fstest.MapFS{"index.md": {Data: []byte("---\nokf_version: 0.3\n---\n")}})
	if b.Version != "0.3" {
		t.Errorf("unquoted okf_version read as %q, want 0.3", b.Version)
	}
}

func TestLintRootIndexMetadataAllowed(t *testing.T) {
	b, err := OpenFS(fstest.MapFS{
		"index.md":     {Data: []byte("---\nokf_version: \"0.3\"\ntitle: T\ndescription: D.\nlicense: LICENSE.txt\nx-acme-owner: me\n---\n")},
		"sub/index.md": {Data: []byte("---\ntitle: no\n---\n")},
		"log.md":       {Data: []byte("---\nokf_version: \"0.3\"\n---\n## 2026-01-01\n* x\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	issues := Lint(b)
	for _, is := range issues {
		if is.File == "index.md" {
			t.Errorf("root index metadata flagged: %s", is)
		}
	}
	if !hasRule(issues, "index-frontmatter", SeverityError) || !hasRule(issues, "log-frontmatter", SeverityError) {
		t.Errorf("want errors for sub/index.md and log.md frontmatter:\n%s", render(issues))
	}
}

func TestHasComputationBlock(t *testing.T) {
	tests := []struct {
		name string
		body string
		want bool
	}{
		{"h1", "# Computation\n\n```sql\nSELECT 1\n```\n", true},
		{"any level", "### Computation\n~~~\nx\n~~~\n", true},
		{"subsection stays inside", "# Computation\n## Detail\n```\nx\n```\n", true},
		{"same level ends it", "## Computation\ntext\n## Notes\n```\nx\n```\n", false},
		{"higher level ends it", "## Computation\ntext\n# Notes\n```\nx\n```\n", false},
		{"block before section", "```\nx\n```\n# Computation\ntext\n", false},
		{"heading inside fence ignored", "```\n# Computation\n```\ntext\n", false},
		{"other heading text", "# Computations\n```\nx\n```\n", false},
		{"no section", "```\nx\n```\n", false},
	}
	for _, tt := range tests {
		if got := hasComputationBlock(tt.body); got != tt.want {
			t.Errorf("%s: hasComputationBlock = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestNilBundleQueries(t *testing.T) {
	var b *Bundle
	if got, ok := b.ResolvePath("a/b", "c.md"); !ok || got != "a/c.md" {
		t.Errorf("ResolvePath = %q, %v, want a/c.md, true", got, ok)
	}
	if got, ok := b.Current("a"); got != "" || ok {
		t.Errorf("Current = %q, %v, want empty ID, false", got, ok)
	}
	if b.Attestable("a") || len(b.Links("a")) != 0 || len(b.Edges("a")) != 0 {
		t.Error("nil bundle reported attestations or links")
	}
}
