package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"navtex/internal/atomicfile"
	"navtex/internal/config"
)

// Named report orders (SERVER_DESIGN §62): the built-in "Standard" order and the ones administrators save, kept in the
// data folder so that every administrator's browser sees the same list. Choosing one sets report.sort.

const (
	reportOrdersFile = "navtexd_report_orders.json"
	reportOrdersMax  = 30 // saved orders
	reportOrderName  = 40 // characters in a name
)

// namedOrder is a named value of report.sort.
type namedOrder struct {
	Name string `json:"name"`
	Sort string `json:"sort"`
}

// builtinOrders cannot be replaced or deleted.
var builtinOrders = []namedOrder{{"Standard", config.DefaultReportSort}}

type reportOrders struct {
	mu   sync.Mutex
	path string
	list []namedOrder
}

func openReportOrders(dir string) *reportOrders {
	o := &reportOrders{path: filepath.Join(dir, reportOrdersFile)}
	if b, err := os.ReadFile(o.path); err == nil {
		var l []namedOrder
		if json.Unmarshal(b, &l) == nil {
			for _, x := range l {
				if _, err := config.ParseReportSort(x.Sort); err == nil && x.Name != "" {
					o.list = append(o.list, x)
				}
			}
		}
	}
	return o
}

func (o *reportOrders) all() []namedOrder {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]namedOrder{}, o.list...)
}

func (o *reportOrders) saveLocked() error {
	b, err := json.MarshalIndent(o.list, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(o.path, append(b, '\n'), 0o644)
}

// cleanOrderName tidies a name (spaces collapsed) and checks it.
func cleanOrderName(n string) (string, error) {
	n = strings.Join(strings.Fields(n), " ")
	if n == "" {
		return "", errors.New("the order needs a name")
	}
	if len([]rune(n)) > reportOrderName {
		return "", fmt.Errorf("a name can be at most %d characters", reportOrderName)
	}
	for _, r := range n {
		if !unicode.IsPrint(r) {
			return "", errors.New("the name has a character that cannot be shown")
		}
	}
	for _, b := range builtinOrders {
		if strings.EqualFold(b.Name, n) {
			return "", fmt.Errorf("%q is a built-in order; please choose another name", b.Name)
		}
	}
	return n, nil
}

// set saves sort under name, replacing an order of that name (case ignored).
func (o *reportOrders) set(name, sort string) (namedOrder, error) {
	name, err := cleanOrderName(name)
	if err != nil {
		return namedOrder{}, err
	}
	if _, err := config.ParseReportSort(sort); err != nil {
		return namedOrder{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	x := namedOrder{name, strings.ToLower(strings.TrimSpace(sort))}
	for i := range o.list {
		if strings.EqualFold(o.list[i].Name, name) {
			o.list[i] = x
			return x, o.saveLocked()
		}
	}
	if len(o.list) >= reportOrdersMax {
		return namedOrder{}, fmt.Errorf("there can be at most %d saved orders; delete one first", reportOrdersMax)
	}
	o.list = append(o.list, x)
	return x, o.saveLocked()
}

func (o *reportOrders) remove(name string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i := range o.list {
		if strings.EqualFold(o.list[i].Name, strings.TrimSpace(name)) {
			o.list = append(o.list[:i], o.list[i+1:]...)
			return o.saveLocked()
		}
	}
	return fmt.Errorf("there is no saved order %q", name)
}

func (s *Server) reportOrderRoutes(mux *http.ServeMux, tunnel bool) {
	mux.HandleFunc("GET /api/report/orders", s.admin(tunnel, s.reportOrderList))
	mux.HandleFunc("PUT /api/report/orders", s.admin(tunnel, func(w http.ResponseWriter, r *http.Request, id Identity) {
		var b namedOrder
		if err := readBody(r, &b); err != nil {
			fail(w, 400, err)
			return
		}
		if _, err := s.orders.set(b.Name, b.Sort); err != nil {
			fail(w, 400, err)
			return
		}
		s.reportOrderList(w, r, id)
	}))
	mux.HandleFunc("POST /api/report/orders/delete", s.admin(tunnel, func(w http.ResponseWriter, r *http.Request, id Identity) {
		var b namedOrder
		if err := readBody(r, &b); err != nil {
			fail(w, 400, err)
			return
		}
		if err := s.orders.remove(b.Name); err != nil {
			fail(w, 404, err)
			return
		}
		s.reportOrderList(w, r, id)
	}))
}

// reportOrderList: the built-in and saved orders, and report.sort as it is now (normalised, "" as the default).
func (s *Server) reportOrderList(w http.ResponseWriter, r *http.Request, id Identity) {
	writeJSON(w, 200, map[string]any{"builtin": builtinOrders, "saved": s.orders.all(), "current": s.currentSort()})
}
