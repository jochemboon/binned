package target

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const MediaTypeELF = "application/x-binbrowse-elf"

// Preference represents a client's weighted preference for a guest OS and/or CPU architecture.
// An empty OS or Arch acts as a wildcard matching any OS or Arch.
type Preference struct {
	OS   OS
	Arch Arch
	Q    float64
}

// Matches reports whether t satisfies p.
func (p Preference) Matches(t Target) bool {
	if p.OS != "" && p.OS != t.OS {
		return false
	}
	if p.Arch != "" && p.Arch != t.Arch {
		return false
	}
	return true
}

// FormatAcceptHeader builds an HTTP Accept header advertising prioritized ELF targets.
func FormatAcceptHeader(prefs []Preference) string {
	if len(prefs) == 0 {
		return MediaTypeELF
	}
	parts := make([]string, 0, len(prefs))
	for _, p := range prefs {
		var sb strings.Builder
		sb.WriteString(MediaTypeELF)
		if p.OS != "" {
			sb.WriteString("; os=")
			sb.WriteString(string(p.OS))
		}
		if p.Arch != "" {
			sb.WriteString("; arch=")
			sb.WriteString(string(p.Arch))
		}
		if p.Q > 0 && p.Q < 1.0 {
			sb.WriteString(fmt.Sprintf("; q=%.2g", p.Q))
		}
		parts = append(parts, sb.String())
	}
	return strings.Join(parts, ", ")
}

// FormatArchHeader returns a deduplicated comma-separated X-BinBrowse-Arch header value.
func FormatArchHeader(prefs []Preference) string {
	seen := make(map[Arch]bool)
	var out []string
	for _, p := range prefs {
		if p.Arch == "" || seen[p.Arch] {
			continue
		}
		seen[p.Arch] = true
		out = append(out, string(p.Arch))
	}
	return strings.Join(out, ", ")
}

// FormatOSHeader returns a deduplicated comma-separated X-BinBrowse-OS header value.
func FormatOSHeader(prefs []Preference) string {
	seen := make(map[OS]bool)
	var out []string
	for _, p := range prefs {
		if p.OS == "" || seen[p.OS] {
			continue
		}
		seen[p.OS] = true
		out = append(out, string(p.OS))
	}
	return strings.Join(out, ", ")
}

// ParsePreferences parses client target preferences from HTTP Accept, X-BinBrowse-Arch,
// X-BinBrowse-OS, and optional query overrides.
// Returns the ordered preference list and whether the client requested an explicit constraint
// (i.e. without a wildcard fallback).
func ParsePreferences(acceptHeader, archHeader, osHeader string) (prefs []Preference, explicit bool) {
	// Explicit X-BinBrowse-Arch / X-BinBrowse-OS headers (if provided alongside non-parameterized Accept,
	// or as direct client hints) combine cleanly with Accept.
	var hasWildcard bool

	if strings.TrimSpace(acceptHeader) != "" {
		for _, rawItem := range strings.Split(acceptHeader, ",") {
			item := strings.TrimSpace(rawItem)
			if item == "" {
				continue
			}
			segs := strings.Split(item, ";")
			media := strings.ToLower(strings.TrimSpace(segs[0]))
			if media == "*/*" || media == "application/*" {
				hasWildcard = true
				continue
			}
			if media != MediaTypeELF && media != "application/octet-stream" && media != "application/x-elf" && media != "application/x-executable" {
				continue
			}
			p := Preference{Q: 1.0}
			invalidParam := false
			for _, param := range segs[1:] {
				k, v, ok := strings.Cut(param, "=")
				if !ok {
					continue
				}
				k = strings.ToLower(strings.TrimSpace(k))
				v = strings.Trim(strings.TrimSpace(v), `"`)
				switch k {
				case "arch":
					if v == "*" {
						continue
					}
					a, ok := ParseArch(v)
					if !ok {
						invalidParam = true
					} else {
						p.Arch = a
					}
				case "os":
					if v == "*" {
						continue
					}
					o, ok := ParseOS(v)
					if !ok {
						invalidParam = true
					} else {
						p.OS = o
					}
				case "q":
					if qf, err := strconv.ParseFloat(v, 64); err == nil {
						if qf < 0 {
							qf = 0
						}
						if qf > 1 {
							qf = 1
						}
						p.Q = qf
					}
				}
			}
			if invalidParam {
				// Record an unmatchable explicit constraint so unknown arches don't silently act as wildcard.
				explicit = true
				continue
			}
			if p.Q <= 0 {
				continue
			}
			if p.OS == "" && p.Arch == "" {
				hasWildcard = true
			} else {
				explicit = true
			}
			prefs = append(prefs, p)
		}
	}

	// If Accept did not enumerate explicit targets, consult X-BinBrowse-Arch / X-BinBrowse-OS.
	if len(prefs) == 0 && (strings.TrimSpace(archHeader) != "" || strings.TrimSpace(osHeader) != "") {
		var arches []Arch
		var oses []OS
		unknown := false
		for _, tok := range strings.Split(archHeader, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" || tok == "*" {
				continue
			}
			if a, ok := ParseArch(tok); ok {
				arches = append(arches, a)
			} else {
				unknown = true
			}
		}
		for _, tok := range strings.Split(osHeader, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" || tok == "*" {
				continue
			}
			if o, ok := ParseOS(tok); ok {
				oses = append(oses, o)
			} else {
				unknown = true
			}
		}
		if len(arches) > 0 || len(oses) > 0 || unknown {
			explicit = true
		}
		if len(oses) == 0 {
			oses = []OS{""}
		}
		if len(arches) == 0 {
			arches = []Arch{""}
		}
		if !unknown || len(arches) > 1 || len(oses) > 1 || arches[0] != "" || oses[0] != "" {
			q := 1.0
			for _, o := range oses {
				for _, a := range arches {
					if o == "" && a == "" {
						continue
					}
					prefs = append(prefs, Preference{OS: o, Arch: a, Q: q})
					if q > 0.1 {
						q -= 0.05
					}
				}
			}
		}
	}

	sort.SliceStable(prefs, func(i, j int) bool {
		return prefs[i].Q > prefs[j].Q
	})

	if hasWildcard {
		explicit = false
	}
	return prefs, explicit
}

// SelectBest picks the highest-priority target from available matching prefs.
// When explicit is false and no preference matches (or prefs is empty), it selects a deterministic default.
func SelectBest(prefs []Preference, explicit bool, available []Target) (Target, bool) {
	if len(available) == 0 {
		return Target{}, false
	}
	availSorted := append([]Target(nil), available...)
	sortTargetsCanonically(availSorted)

	if len(prefs) > 0 {
		for _, p := range prefs {
			for _, cand := range availSorted {
				if p.Matches(cand) {
					return cand, true
				}
			}
		}
		if explicit {
			return Target{}, false
		}
	} else if explicit {
		return Target{}, false
	}

	// Deterministic default when client didn't restrict targets: prefer linux/x86_64, then linux/aarch64, then first.
	for _, preferred := range []Target{
		{OS: OSLinux, Arch: ArchX86_64},
		{OS: OSLinux, Arch: ArchAArch64},
		{OS: OSLinux, Arch: ArchRISCV64},
	} {
		for _, cand := range availSorted {
			if cand == preferred {
				return cand, true
			}
		}
	}
	return availSorted[0], true
}

func sortTargetsCanonically(targets []Target) {
	osOrder := map[OS]int{
		OSLinux:     0,
		OSFreeBSD:   1,
		OSNetBSD:    2,
		OSOpenBSD:   3,
		OSUnikernel: 4,
	}
	archOrder := map[Arch]int{
		ArchX86_64:      0,
		ArchAArch64:     1,
		ArchRISCV64:     2,
		ArchPPC64LE:     3,
		ArchLoongArch64: 4,
	}
	sort.Slice(targets, func(i, j int) bool {
		oi, okI := osOrder[targets[i].OS]
		oj, okJ := osOrder[targets[j].OS]
		if !okI {
			oi = 99
		}
		if !okJ {
			oj = 99
		}
		if oi != oj {
			return oi < oj
		}
		ai, okAI := archOrder[targets[i].Arch]
		aj, okAJ := archOrder[targets[j].Arch]
		if !okAI {
			ai = 99
		}
		if !okAJ {
			aj = 99
		}
		if ai != aj {
			return ai < aj
		}
		return targets[i].String() < targets[j].String()
	})
}
