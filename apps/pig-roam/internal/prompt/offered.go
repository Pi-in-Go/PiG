package prompt

// Ported from apps/p4/plugins/prompt/offered.ts.

// Switches holds the two switches shared by skills and prompt templates things (offered.ts:10).
type Switches struct {
	User    bool `json:"user"`
	Project bool `json:"project"`
}

// Source identifies which switch an entry comes from: "user" or "project" (offered.ts:13).
type Source string

const (
	SourceUser    Source = "user"
	SourceProject Source = "project"
)

// Enabled reports whether s enables src.
func (s Switches) Enabled(src Source) bool {
	switch src {
	case SourceUser:
		return s.User
	case SourceProject:
		return s.Project
	default:
		return false
	}
}

// OfferedEntry is implemented by skill and template entries filtered by Offered.
type OfferedEntry interface {
	EntryName() string
	EntryPath() string
	EntrySource() Source
}

// Taken describes an entry left out because an earlier offered entry took its name (offered.ts:19).
type Taken struct {
	Path   string `json:"path"`
	Source Source `json:"source"`
	By     string `json:"by"`
}

// OfferedResult is the output of Offered: the kept entries and those left out for name clashes.
type OfferedResult[E OfferedEntry] struct {
	Offered []E     `json:"offered"`
	Taken   []Taken `json:"taken"`
}

// Offered filters entries by switches, keeping the first entry of each name and reporting
// later entries of a taken name in Taken with the kept entry's path (offered.ts:22-38).
func Offered[E OfferedEntry](entries []E, switches Switches) OfferedResult[E] {
	kept := make([]E, 0, len(entries))
	taken := make([]Taken, 0)
	named := make(map[string]string, len(entries))
	for _, entry := range entries {
		src := entry.EntrySource()
		if !switches.Enabled(src) {
			continue
		}
		name := entry.EntryName()
		if by, exists := named[name]; exists {
			taken = append(taken, Taken{
				Path:   entry.EntryPath(),
				Source: src,
				By:     by,
			})
		} else {
			named[name] = entry.EntryPath()
			kept = append(kept, entry)
		}
	}
	return OfferedResult[E]{
		Offered: kept,
		Taken:   taken,
	}
}
