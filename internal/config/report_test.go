package config

import (
	"reflect"
	"testing"
)

func TestParseReportSort(t *testing.T) {
	def, err := ParseReportSort("")
	if err != nil || !reflect.DeepEqual(def, []ReportLevel{{"frequency", "heading"}, {"channel", "blank"}, {"time", "none"}}) {
		t.Fatalf("default: %v %v", def, err)
	}
	if l, err := ParseReportSort("none"); err != nil || len(l) != 0 {
		t.Errorf("none: %v %v", l, err)
	}
	if l, err := ParseReportSort(" Station:Heading , b1 "); err != nil || !reflect.DeepEqual(l, []ReportLevel{{"station", "heading"}, {"b1", "none"}}) {
		t.Errorf("loose spelling: %v %v", l, err)
	}
	for _, bad := range []string{"freq:heading", "b1:line", "b1,b1", "time:heading,time:none"} {
		if _, err := ParseReportSort(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	c := Default()
	c.Report.Sort = "navarea:bogus"
	if c.Validate() == nil {
		t.Error("a bad report.sort passed validation")
	}
}
