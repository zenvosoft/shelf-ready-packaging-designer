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

// DesignRow is a design with its calculation and findings.
type DesignRow struct {
	Design
	Product  Product
	Board    Board
	Rules    RuleSet
	R        Result
	Findings []Finding
	Fails    int // required rules that are broken
	Waiting  int // required points that are open
	Wishes   int // recommendations that are not met
}

// Ready reports whether every required rule is met.
func (d DesignRow) Ready() bool { return d.Fails == 0 && d.Waiting == 0 }

// Outdated reports whether an approved design no longer meets the rules, for
// example because the retailer changed them.
func (d DesignRow) Outdated() bool {
	return d.Status == Approved && d.Fails+d.Waiting > 0 && (d.Exception == "" || d.Revision != d.Rules.Revision)
}

func (d *DesignRow) count() {
	d.Fails, d.Waiting, d.Wishes = 0, 0, 0
	for _, f := range d.Findings {
		switch {
		case f.Wish && f.State != Pass:
			d.Wishes++
		case f.State == Fail:
			d.Fails++
		case f.State == Open:
			d.Waiting++
		}
	}
}

func (s *Service) row(tx *store.Tx, d Design) (r DesignRow, err error) {
	r.Design = d
	if r.Product, err = s.products.Get(tx, d.ProductID); err != nil {
		return r, err
	}
	if r.Board, err = s.boards.Get(tx, d.BoardID); err != nil {
		return r, err
	}
	if r.Rules, err = s.rules.Get(tx, d.RuleSetID); err != nil {
		return r, err
	}
	cfg := s.config(tx)
	r.R = Calculate(cfg, r.Product, r.Board, r.Rules, d)
	r.Findings = Judge(cfg, r.Product, r.Board, r.Rules, d, r.R, s.lastTrials(tx, d.ID))
	r.count()
	return r, nil
}

func (s *Service) lastTrials(tx *store.Tx, designID int64) map[string]bool {
	last := map[string]Trial{}
	for _, t := range s.trials.List(tx, func(t Trial) bool { return t.DesignID == designID }) {
		if old, found := last[t.Kind]; !found || !t.Date.Before(old.Date) {
			last[t.Kind] = t
		}
	}
	out := map[string]bool{}
	for k, t := range last {
		out[k] = t.Passed
	}
	return out
}

func (s *Service) designRows(tx *store.Tx, keep func(Design) bool) (out []DesignRow, err error) {
	for _, d := range s.designs.List(tx, keep) {
		r, err := s.row(tx, d)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].ID > out[b].ID })
	return out, nil
}

// DesignFilter selects designs. State is empty for all that are in use.
type DesignFilter struct {
	Q       string
	State   string // "", a state, "problem" or "all"
	RuleSet int64
	Product int64
}

// Designs lists designs, newest first.
func (s *Service) Designs(f DesignFilter) (out []DesignRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		rows, err := s.designRows(tx, func(d Design) bool {
			state := f.State == "all" || d.Status == f.State || d.Status != Replaced && (f.State == "" || f.State == "problem")
			return state && (f.RuleSet == 0 || d.RuleSetID == f.RuleSet) && (f.Product == 0 || d.ProductID == f.Product)
		})
		for _, r := range rows {
			if (f.State != "problem" || r.Fails > 0) && has(r.Name+" "+r.Product.Label()+" "+r.Rules.Label(), f.Q) {
				out = append(out, r)
			}
		}
		return err
	})
	return out, err
}

// DesignView is everything about one design.
type DesignView struct {
	DesignRow
	Trials   []Trial
	Others   []DesignRow // the same pack against the rules of other retailers
	Versions []Design
	Front    []Rect // products seen from the front
	Top      []Rect // products seen from above
	History  []audit.Entry
}

// DesignByID returns one design.
func (s *Service) DesignByID(id int64) (v DesignView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		d, err := s.designs.Get(tx, id)
		if err != nil {
			return err
		}
		if v.DesignRow, err = s.row(tx, d); err != nil {
			return err
		}
		v.Trials = s.trials.List(tx, func(t Trial) bool { return t.DesignID == id })
		sort.SliceStable(v.Trials, func(a, b int) bool { return v.Trials[a].Date.After(v.Trials[b].Date) })
		cfg, trials := s.config(tx), s.lastTrials(tx, id)
		for _, rs := range s.rules.List(tx, func(r RuleSet) bool { return r.Active && r.ID != d.RuleSetID }) {
			o := DesignRow{Design: d, Product: v.Product, Board: v.Board, Rules: rs}
			o.R = Calculate(cfg, v.Product, v.Board, rs, d)
			o.Findings = Judge(cfg, v.Product, v.Board, rs, d, o.R, trials)
			o.count()
			v.Others = append(v.Others, o)
		}
		sort.SliceStable(v.Others, func(a, b int) bool { return v.Others[a].Rules.Label() < v.Others[b].Rules.Label() })
		root := s.rootOf(tx, d)
		v.Versions = s.designs.List(tx, func(x Design) bool { return x.ID != id && s.rootOf(tx, x) == root })
		v.Front, v.Top = views(v.DesignRow)
		v.History = s.audit.For(tx, "design", id)
		return nil
	})
	return v, err
}

func (s *Service) rootOf(tx *store.Tx, d Design) int64 {
	for d.ParentID != 0 {
		p, err := s.designs.Get(tx, d.ParentID)
		if err != nil {
			break
		}
		d = p
	}
	return d.ID
}

// views places the products in the opened pack, seen from the front and from above.
func views(d DesignRow) (front, top []Rect) {
	side := (d.R.Width - float64(d.Facings)*d.R.FaceW) / 2
	behind := (d.R.Depth - float64(d.Deep)*d.R.FaceD) / 2
	for i := range d.Facings {
		x := side + float64(i)*d.R.FaceW
		for l := range d.Layers {
			front = append(front, Rect{x, d.R.ShelfHeight - d.R.Bottom - float64(l+1)*d.Product.Height, d.R.FaceW, d.Product.Height})
		}
		for k := range d.Deep {
			top = append(top, Rect{x, behind + float64(k)*d.R.FaceD, d.R.FaceW, d.R.FaceD})
		}
	}
	return front, top
}

// Try calculates a design without storing it.
func (s *Service) Try(d Design) (r DesignRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if err := s.valid(tx, d); err != nil {
			return err
		}
		r, err = s.row(tx, d)
		return err
	})
	return r, err
}

func (s *Service) valid(tx *store.Tx, d Design) error {
	p, err := s.products.Get(tx, d.ProductID)
	if err != nil {
		return fault.Invalid("product_id", "Choose a product.")
	}
	b, err := s.boards.Get(tx, d.BoardID)
	if err != nil {
		return fault.Invalid("board_id", "Choose a board.")
	}
	rs, err := s.rules.Get(tx, d.RuleSetID)
	if err != nil {
		return fault.Invalid("rule_set_id", "Choose the rules of a retailer.")
	}
	if StyleNames[d.Style] == "" {
		return fault.Invalid("style", "Choose a style.")
	}
	if d.Facings < 1 || d.Deep < 1 || d.Layers < 1 || d.Facings > 100 || d.Deep > 100 {
		return fault.Invalid("facings", "Use 1 to 100 products in each direction.")
	}
	if d.Layers > max(p.Layers, 1) {
		return fault.Invalid("layers", "%s may stand in %d layer(s) at most.", p.SKU, max(p.Layers, 1))
	}
	if d.Turned && !p.Turn {
		return fault.Invalid("turned", "%s must show its front to the shopper.", p.SKU)
	}
	h := Calculate(s.config(tx), p, b, rs, d).Height
	switch {
	case d.Lip < 0 || d.Wall < d.Lip:
		return fault.Invalid("wall", "The sides must be at least as high as the front edge.")
	case d.Wall > h:
		return fault.Invalid("wall", "The sides cannot be higher than the closed pack of %.0f mm.", h)
	}
	return nil
}

// SaveDesign adds a design (id 0) or changes a draft.
func (s *Service) SaveDesign(actor string, id int64, in Design) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		if err := s.valid(tx, in); err != nil {
			return err
		}
		detail := fmt.Sprintf("%s, %d x %d x %d, front edge %g mm", in.StyleText(), in.Facings, in.Deep, in.Layers, in.Lip)
		if id == 0 {
			in.Status, in.Version = Draft, 1
			if err := s.designs.Insert(tx, &in); err != nil {
				return err
			}
			id = in.ID
			return s.audit.Add(tx, actor, "created", "design", id, detail)
		}
		old, err := s.designs.Get(tx, id)
		if err != nil {
			return err
		}
		if !old.Open() {
			return fault.Invalid("", "This design is %s. Start a new version to change it.", strings.ToLower(old.StatusText()))
		}
		in.Meta, in.Status, in.Version, in.ParentID = old.Meta, Draft, old.Version, old.ParentID
		if in.RuleSetID == old.RuleSetID && in.Answers == nil {
			in.Answers = old.Answers
		}
		if err := s.designs.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "design", id, detail)
	})
	return id, err
}

// Answer stores the answers to the questions of the retailer. yes holds the
// numbers of the questions that are met; the others are answered with no.
func (s *Service) Answer(actor string, id int64, yes []int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, err := s.designs.Get(tx, id)
		if err != nil {
			return err
		}
		if !d.Open() {
			return fault.Invalid("", "This design is %s. Start a new version to change it.", strings.ToLower(d.StatusText()))
		}
		rs, err := s.rules.Get(tx, d.RuleSetID)
		if err != nil {
			return err
		}
		d.Answers = map[string]bool{}
		n := 0
		for i, q := range rs.Questions {
			d.Answers[q] = slices.Contains(yes, int64(i+1))
			if d.Answers[q] {
				n++
			}
		}
		if err := s.designs.Update(tx, &d); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "answered", "design", id, fmt.Sprintf("%d of %d questions with yes", n, len(rs.Questions)))
	})
}

// Submit hands a design over for approval. Rules that can be calculated must be
// met, and the questions answered. Trials may still be missing.
func (s *Service) Submit(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, err := s.designs.Get(tx, id)
		if err != nil {
			return err
		}
		if !d.Open() {
			return fault.Invalid("", "This design is already %s.", strings.ToLower(d.StatusText()))
		}
		r, err := s.row(tx, d)
		if err != nil {
			return err
		}
		for _, f := range r.Findings {
			if f.Key != "trial" && f.State == Open && !f.Wish {
				return fault.Invalid("", "Still open: %s. %s", f.Label, f.Advice)
			}
		}
		d.Status, d.Note = Submitted, ""
		if err := s.designs.Update(tx, &d); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "submitted", "design", id, fmt.Sprintf("%d rules broken, %d points open", r.Fails, r.Waiting))
	})
}

// Decide approves or rejects a submitted design. A design that breaks a rule
// needs the text of an exception that was agreed with the retailer.
func (s *Service) Decide(actor string, id int64, approve bool, note string) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, err := s.designs.Get(tx, id)
		if err != nil {
			return err
		}
		if d.Status != Submitted {
			return fault.Invalid("", "This design is not waiting for a decision.")
		}
		r, err := s.row(tx, d)
		if err != nil {
			return err
		}
		d.DecidedBy, d.DecidedAt, d.Revision = actor, time.Now().UTC(), r.Rules.Revision
		if !approve {
			if note == "" {
				return fault.Invalid("note", "Write why the design is rejected.")
			}
			d.Status, d.Note = Rejected, note
			if err := s.designs.Update(tx, &d); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "rejected", "design", id, note)
		}
		if !r.Ready() && note == "" {
			for _, f := range r.Findings {
				if f.Blocks() {
					return fault.Invalid("note", "Not met: %s. Approve it only with an exception that the retailer agreed to, and write down who agreed.", f.Label)
				}
			}
		}
		d.Status, d.Note, d.Exception = Approved, "", ""
		if !r.Ready() {
			d.Exception = note
		}
		if err := s.designs.Update(tx, &d); err != nil {
			return err
		}
		if d.ParentID != 0 {
			old, err := s.designs.Get(tx, d.ParentID)
			if err != nil {
				return err
			}
			if old.Status == Approved {
				old.Status = Replaced
				if err := s.designs.Update(tx, &old); err != nil {
					return err
				}
				if err := s.audit.Add(tx, actor, "replaced", "design", old.ID, fmt.Sprintf("by version %d", d.Version)); err != nil {
					return err
				}
			}
		}
		detail := fmt.Sprintf("rules revision %d", d.Revision)
		if d.Exception != "" {
			detail += ", exception: " + d.Exception
		}
		return s.audit.Add(tx, actor, "approved", "design", id, detail)
	})
}

// Copy starts a new version of a design, or a design of its own for the rules
// of another retailer.
func (s *Service) Copy(actor string, id, ruleSetID int64) (int64, error) {
	var next Design
	err := s.db.Update(func(tx *store.Tx) error {
		d, err := s.designs.Get(tx, id)
		if err != nil {
			return err
		}
		next = d
		next.Meta, next.Status, next.Note, next.Exception, next.DecidedBy, next.DecidedAt, next.Revision = store.Meta{}, Draft, "", "", "", time.Time{}, 0
		detail := ""
		if ruleSetID != 0 && ruleSetID != d.RuleSetID {
			rs, err := s.rules.Get(tx, ruleSetID)
			if err != nil {
				return fault.Invalid("rule_set_id", "Choose the rules of a retailer.")
			}
			next.RuleSetID, next.Version, next.ParentID, next.Answers = ruleSetID, 1, 0, nil
			detail = fmt.Sprintf("from design %d, for %s", id, rs.Label())
		} else {
			if d.Status != Approved {
				return fault.Invalid("", "Only an approved design needs a new version. Change this one.")
			}
			if x, found := s.designs.First(tx, func(x Design) bool { return x.ParentID == id }); found {
				return fault.Invalid("", "Version %d exists already: design %d.", x.Version, x.ID)
			}
			next.Version, next.ParentID = d.Version+1, id
			detail = fmt.Sprintf("version %d of design %d", next.Version, id)
		}
		if err := s.designs.Insert(tx, &next); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "created", "design", next.ID, detail)
	})
	return next.ID, err
}

// AddTrial records a test with real packs.
func (s *Service) AddTrial(actor string, in Trial) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, err := s.designs.Get(tx, in.DesignID)
		if err != nil {
			return err
		}
		if d.Status == Replaced {
			return fault.Invalid("", "This version has been replaced.")
		}
		if TrialNames[in.Kind] == "" {
			return fault.Invalid("kind", "Choose the kind of trial.")
		}
		if in.Failed > in.Packs {
			return fault.Invalid("failed", "More packs failed than were tested.")
		}
		if in.Date.After(Today()) {
			return fault.Invalid("date", "The date is in the future.")
		}
		in.By = actor
		if err := s.trials.Insert(tx, &in); err != nil {
			return err
		}
		result := "failed"
		if in.Passed {
			result = "passed"
		}
		return s.audit.Add(tx, actor, "trial "+result, "design", in.DesignID, fmt.Sprintf("%s, %d of %d packs failed. %s", in.KindText(), in.Failed, in.Packs, in.Note))
	})
}

// Configure runs the configurator.
func (s *Service) Configure(base Design, byPallet bool) (out Suggestion, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		base.Facings, base.Deep, base.Layers, base.Turned = 1, 1, 1, false
		if err := s.valid(tx, base); err != nil {
			return err
		}
		p, _ := s.products.Get(tx, base.ProductID)
		b, _ := s.boards.Get(tx, base.BoardID)
		rs, _ := s.rules.Get(tx, base.RuleSetID)
		out = Suggest(s.config(tx), p, b, rs, base, byPallet)
		return nil
	})
	return out, err
}

// Dashboard is the overview.
type Dashboard struct {
	Products int
	Counts   map[string]int
	Submit   []DesignRow // waiting for a decision
	Outdated []DesignRow // approved, but the rules are no longer met
	Broken   []DesignRow // drafts that break rules
	Review   []RuleSet
	BoardKg  float64 // of all approved designs in a year
	Setup    bool
}

// Overview collects the dashboard.
func (s *Service) Overview() (d Dashboard, err error) {
	d.Counts = map[string]int{}
	err = s.db.View(func(tx *store.Tx) error {
		rows, err := s.designRows(tx, func(x Design) bool { return x.Status != Replaced })
		if err != nil {
			return err
		}
		for _, r := range rows {
			d.Counts[r.Status]++
			switch {
			case r.Status == Submitted:
				d.Submit = append(d.Submit, r)
			case r.Outdated():
				d.Outdated = append(d.Outdated, r)
			case r.Open() && r.Fails > 0:
				d.Broken = append(d.Broken, r)
			}
			if r.Status == Approved {
				d.BoardKg += r.R.YearlyBoardKg
			}
		}
		d.Broken = d.Broken[:min(len(d.Broken), 10)]
		d.Review = s.rules.List(tx, func(r RuleSet) bool { return r.Overdue() })
		d.Products = s.products.Count(tx, func(p Product) bool { return p.Active })
		d.Setup = d.Products == 0 || s.boards.Count(tx, every[Board]) == 0 || s.rules.Count(tx, every[RuleSet]) == 0
		return nil
	})
	return d, err
}
