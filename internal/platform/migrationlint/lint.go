// Package migrationlint validates SQL migrations offline: naming, contiguous
// versions, the phase gate, forbidden statements, lock timeouts and
// CONCURRENTLY usage. It needs no database. cmd/migrate validate,
// tools/phasegate and CI use it.
package migrationlint

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Phase is the highest approved product phase and roadmap round.
type Phase struct {
	Code  string // "p0", "p1" or "p2"
	Round int    // v3 roadmap round within the phase (Rd n)
}

func (p Phase) String() string { return fmt.Sprintf("%s-rd%d", p.Code, p.Round) }

// ApprovedPhase is the highest phase whose migrations may exist. It advances
// only after the next phase is approved (plan §8): Rd 0 allows p0 files and no
// tables.
var ApprovedPhase = Phase{Code: "p0", Round: 0}

// Finding is one validation failure.
type Finding struct {
	File    string
	Line    int
	Message string
}

func (f Finding) String() string {
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.Message)
	}
	return fmt.Sprintf("%s: %s", f.File, f.Message)
}

// FileName is the required migration file name pattern.
var FileName = regexp.MustCompile(`^(\d{5})_(p[012])_([a-z0-9_]+)\.sql$`)

// forbidden statements never allowed in any migration (Readiness §8.1).
var forbidden = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`(?i)\bDROP\s+SCHEMA\b`), "DROP SCHEMA is forbidden"},
	{regexp.MustCompile(`(?i)\b(CREATE|DROP)\s+DATABASE\b`), "creating or dropping databases is a bootstrap action, never a migration"},
	{regexp.MustCompile(`(?i)\bALTER\s+DATABASE\b`), "ALTER DATABASE is forbidden"},
	{regexp.MustCompile(`(?i)\b(CREATE|ALTER|DROP)\s+(ROLE|USER)\b`), "role management belongs to the reviewed bootstrap, not migrations"},
	{regexp.MustCompile(`(?i)\b(REASSIGN|DROP)\s+OWNED\b`), "REASSIGN/DROP OWNED is forbidden"},
	{regexp.MustCompile(`(?i)\bALTER\s+SYSTEM\b`), "ALTER SYSTEM is forbidden"},
	{regexp.MustCompile(`(?i)\bCOPY\b[^;]*\bPROGRAM\b`), "COPY ... PROGRAM is forbidden"},
}

var (
	createTable  = regexp.MustCompile(`(?i)\bCREATE\s+(UNLOGGED\s+|TEMP(ORARY)?\s+)?TABLE\b`)
	concurrently = regexp.MustCompile(`(?i)\bCONCURRENTLY\b`)
	lockTimeout  = regexp.MustCompile(`(?i)\bSET\s+(LOCAL\s+)?lock_timeout\b`)
	gooseUp      = regexp.MustCompile(`(?m)^--\s*\+goose\s+Up\s*$`)
	gooseDown    = regexp.MustCompile(`(?m)^--\s*\+goose\s+Down\s*$`)
	noTx         = regexp.MustCompile(`(?m)^--\s*\+goose\s+NO\s+TRANSACTION\s*$`)
)

// Validate checks every *.sql file at the root of fsys against approved.
func Validate(fsys fs.FS, approved Phase) []Finding {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return []Finding{{File: ".", Message: err.Error()}}
	}
	var findings []Finding
	var versions []int
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		m := FileName.FindStringSubmatch(name)
		if m == nil {
			findings = append(findings, Finding{File: name, Message: "name must match NNNNN_p[012]_<description>.sql (lower-case, underscores)"})
			continue
		}
		v, _ := strconv.Atoi(m[1])
		versions = append(versions, v)
		if m[2] > approved.Code {
			findings = append(findings, Finding{File: name, Message: fmt.Sprintf("phase %s is above the approved phase %s", m[2], approved)})
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			findings = append(findings, Finding{File: name, Message: err.Error()})
			continue
		}
		findings = append(findings, validateFile(name, string(data), approved)...)
	}
	sort.Ints(versions)
	for i, v := range versions {
		if v != i+1 {
			findings = append(findings, Finding{File: ".", Message: fmt.Sprintf("versions must be contiguous from 00001; found %05d at position %d", v, i+1)})
			break
		}
	}
	if len(versions) == 0 {
		findings = append(findings, Finding{File: ".", Message: "no migrations found"})
	}
	return findings
}

func validateFile(name, raw string, approved Phase) []Finding {
	var out []Finding
	add := func(line int, msg string) { out = append(out, Finding{File: name, Line: line, Message: msg}) }

	if !gooseUp.MatchString(raw) {
		add(0, "missing '-- +goose Up' annotation")
	}
	code := StripComments(raw)
	up := code
	if loc := gooseDown.FindStringIndex(raw); loc != nil {
		up = code[:loc[0]]
	}
	if !lockTimeout.MatchString(up) {
		add(0, "the Up section must SET lock_timeout (Readiness §8.4)")
	}
	if concurrently.MatchString(code) && !noTx.MatchString(raw) {
		add(lineOf(code, concurrently.FindStringIndex(code)[0]), "CONCURRENTLY requires '-- +goose NO TRANSACTION' in its own migration")
	}
	out = append(out, Forbidden(name, raw)...)
	if approved.Code == "p0" && approved.Round == 0 {
		for _, loc := range createTable.FindAllStringIndex(code, -1) {
			add(lineOf(code, loc[0]), "Rd 0 creates no tables (v3 §19); advance ApprovedPhase only after Rd 1 approval")
		}
	}
	return out
}

// Forbidden reports statements that no SQL file in the repository may contain
// (comments are ignored). tools/sqlguard applies it to every .sql file.
func Forbidden(name, raw string) []Finding {
	code := StripComments(raw)
	var out []Finding
	for _, f := range forbidden {
		for _, loc := range f.re.FindAllStringIndex(code, -1) {
			out = append(out, Finding{File: name, Line: lineOf(code, loc[0]), Message: f.why})
		}
	}
	return out
}

// StripComments blanks SQL comments (-- line comments and /* */ blocks) while
// keeping string literals, dollar-quoted bodies and line numbers intact.
func StripComments(sql string) string {
	b := []byte(sql)
	out := make([]byte, len(b))
	copy(out, b)
	blank := func(i int) {
		if out[i] != '\n' {
			out[i] = ' '
		}
	}
	for i := 0; i < len(b); {
		switch {
		case b[i] == '\'':
			i = skipQuoted(b, i+1)
		case b[i] == '$':
			end := strings.IndexByte(sql[i+1:], '$')
			tag := ""
			if end >= 0 {
				tag = sql[i : i+end+2]
			}
			if end >= 0 && validDollarTag(tag) {
				close := strings.Index(sql[i+len(tag):], tag)
				if close < 0 {
					return string(out)
				}
				i += len(tag) + close + len(tag)
			} else {
				i++
			}
		case b[i] == '-' && i+1 < len(b) && b[i+1] == '-':
			for i < len(b) && b[i] != '\n' {
				blank(i)
				i++
			}
		case b[i] == '/' && i+1 < len(b) && b[i+1] == '*':
			for i < len(b) && !strings.HasPrefix(sql[i:], "*/") {
				blank(i)
				i++
			}
			if i < len(b) {
				blank(i)
				blank(i + 1)
				i += 2
			}
		default:
			i++
		}
	}
	return string(out)
}

// skipQuoted returns the index after the single-quoted literal whose body
// starts at i (” is an escaped quote inside the literal).
func skipQuoted(b []byte, i int) int {
	for i < len(b) {
		if b[i] != '\'' {
			i++
			continue
		}
		if i+1 < len(b) && b[i+1] == '\'' {
			i += 2
			continue
		}
		return i + 1
	}
	return i
}

var dollarTag = regexp.MustCompile(`^\$[A-Za-z_]*\$$`)

func validDollarTag(tag string) bool { return dollarTag.MatchString(tag) }

func lineOf(s string, offset int) int { return strings.Count(s[:offset], "\n") + 1 }
