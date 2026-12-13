package config

import (
	"fmt"
	"strings"
)

// Report holds the options of the Report tab.
type Report struct {
	Sort string `json:"sort" doc:"How reports are ordered and what separates their groups (the default is frequency, then decoding channel, then time). Set it with the selects; written out it is key:separator levels separated by commas, keys frequency, navarea, b1, time, channel, station, comment; separators heading, blank, none; none alone = time order"`
}

// DefaultReportSort is the order reports always had: by frequency (with a heading), by decoding channel (a blank line
// between them), by time.
const DefaultReportSort = "frequency:heading,channel:blank,time:none"

// ReportKeys are the sort keys of report.sort, in the order the Options page lists them.
var ReportKeys = []string{"frequency", "navarea", "b1", "time", "channel", "station", "comment"}

// ReportSeps are the separators of a level, strongest first.
var ReportSeps = []string{"heading", "blank", "none"}

// ReportLevel is one level of report.sort.
type ReportLevel struct{ Key, Sep string }

// ParseReportSort reads report.sort: "" is DefaultReportSort, "none" is no level (time order).
func ParseReportSort(s string) ([]ReportLevel, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		s = DefaultReportSort
	}
	if s == "none" {
		return nil, nil
	}
	var out []ReportLevel
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, sep, ok := strings.Cut(part, ":")
		if !ok {
			sep = "none"
		}
		key, sep = strings.TrimSpace(key), strings.TrimSpace(sep)
		if !contains(ReportKeys, key) {
			return nil, fmt.Errorf("report.sort: unknown key %q (use %s)", key, strings.Join(ReportKeys, ", "))
		}
		if !contains(ReportSeps, sep) {
			return nil, fmt.Errorf("report.sort: unknown separator %q after %s (use heading, blank or none)", sep, key)
		}
		if seen[key] {
			return nil, fmt.Errorf("report.sort: %s is used twice", key)
		}
		seen[key] = true
		out = append(out, ReportLevel{key, sep})
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
