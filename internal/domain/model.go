// Package domain holds the rules of shelf-ready packaging: products, board
// grades, the rule sets of retailers, and designs that are calculated and
// checked against them. It knows nothing about HTTP.
package domain

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/audit"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/fault"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/store"
)

// Styles of a pack.
const (
	CaseTear = "case" // slotted case, opened along a perforated line
	TrayHood = "hood" // tray with a hood that is lifted off
	TrayFilm = "film" // tray with shrink film
)

// StyleNames are the styles in words.
var StyleNames = map[string]string{CaseTear: "Case with tear line", TrayHood: "Tray with hood", TrayFilm: "Tray with film"}

// Design states.
const (
	Draft     = "draft"
	Submitted = "submitted"
	Approved  = "approved"
	Rejected  = "rejected"
	Replaced  = "replaced" // by a newer approved version
)

// Kinds of trials with real packs.
const (
	TrialOpening   = "opening"
	TrialShelf     = "shelf"
	TrialTransport = "transport"
	TrialPressure  = "compression"
)

// TrialNames are the kinds of trials in words.
var TrialNames = map[string]string{TrialOpening: "Opening by hand", TrialShelf: "Placing on the shelf", TrialTransport: "Transport", TrialPressure: "Compression test"}

// Settings are the assumptions of the calculation. There is at most one record.
type Settings struct {
	store.Meta
	Clearance float64 `json:"clearance"` // mm of air in width and in depth
	Headroom  float64 `json:"headroom"`  // mm above the products
	Flap      float64 `json:"flap"`      // glue flap of a case or hood, mm
	Offcut    float64 `json:"offcut"`    // board lost in cutting, percent of what is bought
	TearLoss  float64 `json:"tear_loss"` // strength lost by a perforated line, percent
	Currency  string  `json:"currency"`
}

var defaults = Settings{Clearance: 3, Headroom: 2, Flap: 35, Offcut: 8, TearLoss: 20, Currency: "EUR"}

// Product is one consumer unit. Width and height are the side the shopper sees.
type Product struct {
	store.Meta
	SKU    string  `json:"sku"`
	Name   string  `json:"name"`
	Width  float64 `json:"width"` // mm
	Depth  float64 `json:"depth"`
	Height float64 `json:"height"`
	Weight float64 `json:"weight"` // g, gross
	Layers int64   `json:"layers"` // how many may stand on each other in a pack
	Turn   bool    `json:"turn"`   // may be turned so that the depth faces the shopper
	Bears  bool    `json:"bears"`  // carries the load of a stack, like a can
	Active bool    `json:"active"`
}

// Label names a product in lists.
func (p Product) Label() string { return p.SKU + " " + p.Name }

// Board is a corrugated board grade.
type Board struct {
	store.Meta
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Thickness float64 `json:"thickness"` // mm
	Grammage  float64 `json:"grammage"`  // g/m2
	ECT       float64 `json:"ect"`       // edge crush, kN/m
	Recycled  float64 `json:"recycled"`  // percent
	Cost      float64 `json:"cost"`      // per m2
	Active    bool    `json:"active"`
}

// Label names a board in lists.
func (b Board) Label() string { return b.Code + " " + b.Name }

// RuleDef describes a rule with a number.
type RuleDef struct {
	Key   string
	Label string
	Unit  string
	Min   bool // the value must reach the limit; otherwise it must not exceed it
	Shape bool // follows from the arrangement, so the configurator can use it
}

// RuleDefs are the rules that can be filled in for a retailer.
var RuleDefs = []RuleDef{
	{"min_width", "Pack width at least", "mm", true, true},
	{"max_width", "Pack width at most", "mm", false, true},
	{"max_depth", "Pack depth at most", "mm", false, true},
	{"shelf_depth", "Depth of the shelf", "mm", false, true},
	{"max_height", "Closed pack height at most", "mm", false, true},
	{"max_shelf_height", "Height on the shelf at most", "mm", false, true},
	{"max_weight", "Gross weight at most", "kg", false, true},
	{"min_facings", "Products side by side at least", "", true, true},
	{"min_units", "Products in a pack at least", "", true, true},
	{"max_units", "Products in a pack at most", "", false, true},
	{"min_days", "A pack lasts at least", "days", true, true},
	{"max_days", "A pack lasts at most", "days", false, true},
	{"max_lip", "Front edge at most", "mm", false, true},
	{"min_visible", "Visible front of the product at least", "%", true, true},
	{"min_fill", "Pallet area used at least", "%", true, true},
	{"min_stack", "Strength for the pallet stack at least", "times the load", true, true},
	{"min_recycled", "Recycled fibre at least", "%", true, true},
	{"no_plastic", "No plastic parts or film (enter 1)", "", true, true},
	{"max_steps", "Steps to open at most", "", false, false},
	{"max_colours", "Printed colours at most", "", false, false},
	{"min_barcodes", "Sides with a barcode at least", "", true, false},
}

// RuleSet is what one retailer asks for in one product group. All values are
// entered by the user from the document of the retailer.
type RuleSet struct {
	store.Meta
	Retailer  string             `json:"retailer"`
	Group     string             `json:"group"`
	Source    string             `json:"source"`    // document and its version
	ReviewBy  time.Time          `json:"review"`    // look for a newer document until then
	Limits    map[string]float64 `json:"limits"`    // by the key of the rule; missing = no rule
	Wishes    []string           `json:"wishes"`    // keys that are only recommended
	Questions []string           `json:"questions"` // answered by the designer
	Trials    []string           `json:"trials"`    // kinds that must be passed
	PalletL   float64            `json:"pallet_l"`  // mm
	PalletW   float64            `json:"pallet_w"`
	PalletH   float64            `json:"pallet_h"` // the empty pallet
	LoadH     float64            `json:"load_h"`   // highest loaded pallet
	LoadKg    float64            `json:"load_kg"`  // heaviest load without the pallet
	Revision  int64              `json:"revision"`
	Active    bool               `json:"active"`
}

// Label names a rule set in lists.
func (r RuleSet) Label() string {
	if r.Group == "" {
		return r.Retailer
	}
	return r.Retailer + ", " + r.Group
}

// Overdue reports whether the rules should be compared with the retailer's document again.
func (r RuleSet) Overdue() bool {
	return r.Active && !r.ReviewBy.IsZero() && r.ReviewBy.Before(Today())
}

// Design is one version of a display pack.
type Design struct {
	store.Meta
	Name      string          `json:"name"`
	ProductID int64           `json:"product_id"`
	RuleSetID int64           `json:"rule_set_id"`
	BoardID   int64           `json:"board_id"`
	Style     string          `json:"style"`
	Facings   int64           `json:"facings"` // side by side
	Deep      int64           `json:"deep"`    // one behind the other
	Layers    int64           `json:"layers"`
	Turned    bool            `json:"turned"`
	Lip       float64         `json:"lip"`  // front edge on the shelf, outside, mm
	Wall      float64         `json:"wall"` // sides and back on the shelf, outside, mm
	Steps     int64           `json:"steps"`
	Colours   int64           `json:"colours"`
	Barcodes  int64           `json:"barcodes"`
	Plastic   bool            `json:"plastic"` // window, tape or handle
	Sales     float64         `json:"sales"`   // units sold in one shop in a week
	Shops     int64           `json:"shops"`
	Answers   map[string]bool `json:"answers"` // by the text of the question
	Version   int64           `json:"version"`
	ParentID  int64           `json:"parent_id"` // the version before
	Status    string          `json:"status"`
	Note      string          `json:"note"`      // reason of a rejection
	Exception string          `json:"exception"` // agreed with the retailer
	DecidedBy string          `json:"decided_by"`
	DecidedAt time.Time       `json:"decided_at"`
	Revision  int64           `json:"revision"` // of the rules at the approval
}

// Open reports whether the design can still be changed.
func (d Design) Open() bool { return d.Status == Draft || d.Status == Rejected }

// StyleText is the style in words.
func (d Design) StyleText() string { return StyleNames[d.Style] }

// StatusText is the state in words.
func (d Design) StatusText() string {
	return map[string]string{Draft: "Draft", Submitted: "To be approved", Approved: "Approved", Rejected: "Rejected", Replaced: "Replaced"}[d.Status]
}

// StatusKind is the colour of the state.
func (d Design) StatusKind() string {
	return map[string]string{Draft: "info", Submitted: "warn", Approved: "good", Rejected: "bad", Replaced: "muted"}[d.Status]
}

// Trial is a test with real packs.
type Trial struct {
	store.Meta
	DesignID int64     `json:"design_id"`
	Kind     string    `json:"kind"`
	Date     time.Time `json:"date"`
	Packs    int64     `json:"packs"`
	Failed   int64     `json:"failed"`
	Passed   bool      `json:"passed"`
	Note     string    `json:"note"`
	By       string    `json:"by"`
}

// KindText is the kind in words.
func (t Trial) KindText() string { return TrialNames[t.Kind] }

// Service gives access to the records.
type Service struct {
	db       *store.DB
	audit    *audit.Log
	settings *store.Table[Settings, *Settings]
	products *store.Table[Product, *Product]
	boards   *store.Table[Board, *Board]
	rules    *store.Table[RuleSet, *RuleSet]
	designs  *store.Table[Design, *Design]
	trials   *store.Table[Trial, *Trial]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, audit: log,
		settings: store.NewTable[Settings](db, "settings"),
		products: store.NewTable[Product](db, "products"),
		boards:   store.NewTable[Board](db, "boards"),
		rules:    store.NewTable[RuleSet](db, "rule_sets"),
		designs:  store.NewTable[Design](db, "designs"),
		trials:   store.NewTable[Trial](db, "trials"),
	}
}

// Today is the start of the current day.
func Today() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
}

func every[T any](T) bool { return true }

func has(text, q string) bool { return strings.Contains(strings.ToLower(text), strings.ToLower(q)) }

func (s *Service) config(tx *store.Tx) Settings {
	if v, found := s.settings.First(tx, every[Settings]); found {
		return v
	}
	return defaults
}

// Settings returns the assumptions of the calculation.
func (s *Service) Settings() (v Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error { v = s.config(tx); return nil })
	return v, err
}

// SaveSettings replaces the assumptions.
func (s *Service) SaveSettings(actor string, in Settings) error {
	return s.db.Update(func(tx *store.Tx) error {
		old, found := s.settings.First(tx, every[Settings])
		in.Meta = old.Meta
		var err error
		if found {
			err = s.settings.Update(tx, &in)
		} else {
			err = s.settings.Insert(tx, &in)
		}
		if err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "changed", "settings", in.ID, fmt.Sprintf("clearance %g mm, headroom %g mm, flap %g mm, offcut %g %%, tear line %g %%", in.Clearance, in.Headroom, in.Flap, in.Offcut, in.TearLoss))
	})
}

// Products lists products by article number.
func (s *Service) Products(q string, activeOnly bool) (out []Product, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.products.List(tx, func(p Product) bool { return (p.Active || !activeOnly) && has(p.Label(), q) })
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].SKU < out[b].SKU })
	return out, err
}

// ProductByID returns one product.
func (s *Service) ProductByID(id int64) (p Product, err error) {
	err = s.db.View(func(tx *store.Tx) error { p, err = s.products.Get(tx, id); return err })
	return p, err
}

// SaveProduct adds a product (id 0) or changes one. Designs are calculated with
// the new values from then on.
func (s *Service) SaveProduct(actor string, id int64, in Product) error {
	in.SKU = strings.ToUpper(in.SKU)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.products.First(tx, func(p Product) bool { return p.SKU == in.SKU && p.ID != id }); dup {
			return fault.Invalid("sku", "Product %s exists already.", in.SKU)
		}
		detail := fmt.Sprintf("%s, %g x %g x %g mm, %g g", in.Label(), in.Width, in.Depth, in.Height, in.Weight)
		if id == 0 {
			in.Active = true
			if err := s.products.Insert(tx, &in); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "created", "product", in.ID, detail)
		}
		old, err := s.products.Get(tx, id)
		if err != nil {
			return err
		}
		in.Meta = old.Meta
		if err := s.products.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "product", id, detail)
	})
}

// Boards lists board grades by code.
func (s *Service) Boards(activeOnly bool) (out []Board, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.boards.List(tx, func(b Board) bool { return b.Active || !activeOnly })
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Code < out[b].Code })
	return out, err
}

// BoardByID returns one board grade.
func (s *Service) BoardByID(id int64) (b Board, err error) {
	err = s.db.View(func(tx *store.Tx) error { b, err = s.boards.Get(tx, id); return err })
	return b, err
}

// SaveBoard adds a board grade (id 0) or changes one.
func (s *Service) SaveBoard(actor string, id int64, in Board) error {
	in.Code = strings.ToUpper(in.Code)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.boards.First(tx, func(b Board) bool { return b.Code == in.Code && b.ID != id }); dup {
			return fault.Invalid("code", "Board %s exists already.", in.Code)
		}
		detail := fmt.Sprintf("%s, %g mm, %g g/m2, ECT %g kN/m, %g %% recycled", in.Label(), in.Thickness, in.Grammage, in.ECT, in.Recycled)
		if id == 0 {
			in.Active = true
			if err := s.boards.Insert(tx, &in); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "created", "board", in.ID, detail)
		}
		old, err := s.boards.Get(tx, id)
		if err != nil {
			return err
		}
		in.Meta = old.Meta
		if err := s.boards.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "board", id, detail)
	})
}

// RuleRow is a rule set with the number of its designs.
type RuleRow struct {
	RuleSet
	Designs int
}

// RuleSets lists rule sets by retailer.
func (s *Service) RuleSets(q string, activeOnly bool) (out []RuleRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, r := range s.rules.List(tx, func(r RuleSet) bool { return (r.Active || !activeOnly) && has(r.Label()+" "+r.Source, q) }) {
			out = append(out, RuleRow{r, s.designs.Count(tx, func(d Design) bool { return d.RuleSetID == r.ID && d.Status != Replaced })})
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Label() < out[b].Label() })
	return out, err
}

// RuleView is a rule set with its history.
type RuleView struct {
	RuleSet
	Designs []DesignRow
	History []audit.Entry
}

// RuleLine is one filled rule.
type RuleLine struct {
	RuleDef
	Limit float64
	Wish  bool
}

// Lines lists the rules that have a value.
func (r RuleSet) Lines() (out []RuleLine) {
	for _, d := range RuleDefs {
		if v, found := r.Limits[d.Key]; found {
			out = append(out, RuleLine{d, v, slices.Contains(r.Wishes, d.Key)})
		}
	}
	return out
}

// RuleSetByID returns one rule set.
func (s *Service) RuleSetByID(id int64) (v RuleView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.RuleSet, err = s.rules.Get(tx, id); err != nil {
			return err
		}
		if v.Designs, err = s.designRows(tx, func(d Design) bool { return d.RuleSetID == id && d.Status != Replaced }); err != nil {
			return err
		}
		v.History = s.audit.For(tx, "rule set", id)
		return nil
	})
	return v, err
}

// SaveRuleSet adds a rule set (id 0) or changes one. Every change counts as a
// new revision, and the audit trail names the rules that changed.
func (s *Service) SaveRuleSet(actor string, id int64, in RuleSet) (int64, error) {
	pairs := [][3]string{{"min_width", "max_width", "width"}, {"min_units", "max_units", "number of products"}, {"min_days", "max_days", "number of days"}}
	for _, p := range pairs {
		low, a := in.Limits[p[0]]
		high, b := in.Limits[p[1]]
		if a && b && low > high {
			return id, fault.Invalid(p[0], "The lowest %s is above the highest.", p[2])
		}
	}
	if in.LoadH <= in.PalletH {
		return id, fault.Invalid("load_h", "The loaded pallet must be higher than the empty one.")
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.rules.First(tx, func(r RuleSet) bool { return strings.EqualFold(r.Label(), in.Label()) && r.ID != id }); dup {
			return fault.Invalid("retailer", "There are rules for %s already.", in.Label())
		}
		if id == 0 {
			in.Active, in.Revision = true, 1
			if err := s.rules.Insert(tx, &in); err != nil {
				return err
			}
			id = in.ID
			return s.audit.Add(tx, actor, "created", "rule set", id, fmt.Sprintf("%s, source: %s, %d rules", in.Label(), in.Source, len(in.Limits)))
		}
		old, err := s.rules.Get(tx, id)
		if err != nil {
			return err
		}
		in.Meta, in.Revision = old.Meta, old.Revision+1
		if err := s.rules.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "rule set", id, fmt.Sprintf("revision %d, source: %s%s", in.Revision, in.Source, changes(old, in)))
	})
	return id, err
}

func changes(old, in RuleSet) string {
	var out strings.Builder
	for _, d := range RuleDefs {
		a, hadA := old.Limits[d.Key]
		b, hasB := in.Limits[d.Key]
		switch {
		case hadA && !hasB:
			fmt.Fprintf(&out, "; %s: %g removed", d.Label, a)
		case !hadA && hasB:
			fmt.Fprintf(&out, "; %s: %g added", d.Label, b)
		case a != b:
			fmt.Fprintf(&out, "; %s: %g to %g", d.Label, a, b)
		case hasB && slices.Contains(old.Wishes, d.Key) != slices.Contains(in.Wishes, d.Key):
			fmt.Fprintf(&out, "; %s: required or recommended changed", d.Label)
		}
	}
	return out.String()
}
