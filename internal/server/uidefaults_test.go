package server

import "testing"

func TestUIDefaults(t *testing.T) {
	dir := t.TempDir()
	u := openUI(dir)
	n, err := u.set(map[string]string{"nx-layout": `{"name":"tabs"}`, "navtex.scope.span": "1", "nx-chan": "1", "nx-report-ids": "[1]", "nx-advanced": "1", "nx-log-5": "x", "nx-log-pane": "{}", "other": "z"})
	if err != nil || n != 3 {
		t.Fatalf("set: %d %v", n, err)
	}
	v := openUI(dir).get()
	if len(v) != 3 || v["nx-layout"] == "" || v["nx-log-pane"] == "" || v["navtex.scope.span"] != "1" {
		t.Fatalf("read back %v", v)
	}
	if _, err := u.set(map[string]string{"nx-layout": string(make([]byte, uiMaxValue+1))}); err == nil {
		t.Error("an oversized value was taken")
	}
	if n, err := u.set(nil); err != nil || n != 0 || len(openUI(dir).get()) != 0 {
		t.Errorf("empty set: %d %v", n, err)
	}
}
