package handlers

import (
	"slices"
	"strings"

	"zenvosoft.com/shelf-ready-packaging-designer/internal/domain"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/web"
)

func masterForm(f *web.Form, base, name string, id int64) editPage {
	if id == 0 {
		return editPage{F: f, Title: "Add " + name, Action: base + "/new", Back: base, New: true}
	}
	return editPage{F: f, Title: "Edit " + name, Action: base + path("/%d/edit", id), Back: base}
}

// optionalID reads the ID of the address, or 0 on the page of a new record.
func optionalID(c *web.Ctx) (int64, error) {
	if c.R.PathValue("id") == "" {
		return 0, nil
	}
	return c.PathID()
}

func (s *server) productList(c *web.Ctx) error {
	rows, err := s.svc.Products(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("products", "Products", d)
}

func (s *server) productNew(c *web.Ctx) error {
	return c.Render("product_form", "Add product", masterForm(web.NewForm(map[string]string{"layers": "1"}), "/products", "product", 0))
}

func (s *server) productEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	p, err := s.svc.ProductByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{
		"sku": p.SKU, "name": p.Name, "width": web.FormatFloat(p.Width), "depth": web.FormatFloat(p.Depth), "height": web.FormatFloat(p.Height), "weight": web.FormatFloat(p.Weight),
		"layers": whole(p.Layers), "turn": web.Checked(p.Turn), "bears": web.Checked(p.Bears), "active": web.Checked(p.Active),
	})
	return c.Render("product_form", "Edit product", masterForm(f, "/products", "product", id))
}

func (s *server) productSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Product{
		SKU: f.Text("sku", "Article number", 40, true), Name: f.Text("name", "Name", 120, true), Width: f.Float("width", "Width", 5, 2000, true), Depth: f.Float("depth", "Depth", 5, 2000, true),
		Height: f.Float("height", "Height", 5, 2000, true), Weight: f.Float("weight", "Weight", 1, 50_000, true), Layers: f.Int("layers", "Layers", 1, 20, true), Turn: f.Bool("turn"), Bears: f.Bool("bears"), Active: f.Bool("active"),
	}
	return submit(c, "product_form", masterForm(f, "/products", "product", id), func() (string, string, error) {
		return "/products", "Product saved.", s.svc.SaveProduct(c.Actor(), id, in)
	})
}

func (s *server) boardList(c *web.Ctx) error {
	rows, err := s.svc.Boards(false)
	if err != nil {
		return err
	}
	d := listPage{}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("boards", "Boards", d)
}

func (s *server) boardNew(c *web.Ctx) error {
	return c.Render("board_form", "Add board", masterForm(web.NewForm(nil), "/boards", "board", 0))
}

func (s *server) boardEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	b, err := s.svc.BoardByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{
		"code": b.Code, "name": b.Name, "thickness": web.FormatFloat(b.Thickness), "grammage": web.FormatFloat(b.Grammage), "ect": web.FormatFloat(b.ECT), "recycled": web.FormatFloat(b.Recycled),
		"cost": web.FormatFloat(b.Cost), "active": web.Checked(b.Active),
	})
	return c.Render("board_form", "Edit board", masterForm(f, "/boards", "board", id))
}

func (s *server) boardSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Board{
		Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 80, true), Thickness: f.Float("thickness", "Thickness", 0.1, 30, true), Grammage: f.Float("grammage", "Basis weight", 50, 5000, true),
		ECT: f.Float("ect", "Edge crush", 0.1, 100, true), Recycled: f.Float("recycled", "Recycled fibre", 0, 100, false), Cost: f.Float("cost", "Cost", 0, 1000, false), Active: f.Bool("active"),
	}
	return submit(c, "board_form", masterForm(f, "/boards", "board", id), func() (string, string, error) {
		return "/boards", "Board saved.", s.svc.SaveBoard(c.Actor(), id, in)
	})
}

func (s *server) ruleList(c *web.Ctx) error {
	rows, err := s.svc.RuleSets(c.Query("q"), false)
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q")}
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("rules", "Retailer rules", d)
}

type rulePage struct {
	domain.RuleView
	TrialNames map[string]string
}

func (s *server) ruleView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.RuleSetByID(id)
	if err != nil {
		return err
	}
	return c.Render("rule", v.Label(), rulePage{v, domain.TrialNames})
}

// ruleField is one rule of the form.
type ruleField struct {
	Name  string
	Label string
	Wish  string
}

type ruleFields struct {
	Limits []ruleField
	Trials []web.Option
}

func ruleForm(f *web.Form, id int64) editPage {
	d := masterForm(f, "/rules", "retailer rules", id)
	if id != 0 {
		d.Back = path("/rules/%d", id)
	}
	x := ruleFields{Trials: trialKinds}
	for _, r := range domain.RuleDefs {
		label := r.Label
		if r.Unit != "" {
			label += ", " + r.Unit
		}
		x.Limits = append(x.Limits, ruleField{"limit_" + r.Key, label, "wish_" + r.Key})
	}
	d.X = x
	return d
}

func (s *server) ruleNew(c *web.Ctx) error {
	return c.Render("rule_form", "Add retailer rules", ruleForm(web.NewForm(nil), 0))
}

func (s *server) ruleEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r, err := s.svc.RuleSetByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{
		"retailer": r.Retailer, "group": r.Group, "source": r.Source, "review": web.FormatDate(r.ReviewBy), "questions": strings.Join(r.Questions, "\n"), "pallet_l": web.FormatFloat(r.PalletL),
		"pallet_w": web.FormatFloat(r.PalletW), "pallet_h": web.FormatFloat(r.PalletH), "load_h": web.FormatFloat(r.LoadH), "load_kg": web.FormatFloat(r.LoadKg), "active": web.Checked(r.Active),
	})
	for k, v := range r.Limits {
		f.Values.Set("limit_"+k, web.FormatFloat(v))
	}
	for _, k := range r.Wishes {
		f.Values.Set("wish_"+k, "on")
	}
	for _, k := range r.Trials {
		f.Values.Set("trial_"+k, "on")
	}
	return c.Render("rule_form", "Edit retailer rules", ruleForm(f, id))
}

func (s *server) ruleSave(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.RuleSet{
		Retailer: f.Text("retailer", "Retailer", 80, true), Group: f.Text("group", "Product group", 80, false), Source: f.Text("source", "Source", 300, true), ReviewBy: f.Date("review", "Date", false),
		Limits: map[string]float64{}, PalletL: f.Float("pallet_l", "Pallet length", 100, 3000, true), PalletW: f.Float("pallet_w", "Pallet width", 100, 3000, true),
		PalletH: f.Float("pallet_h", "Empty pallet", 0, 500, false), LoadH: f.Float("load_h", "Loaded pallet", 100, 4000, true), LoadKg: f.Float("load_kg", "Load", 0, 5000, false), Active: f.Bool("active"),
	}
	for _, r := range domain.RuleDefs {
		if f.Get("limit_"+r.Key) != "" {
			in.Limits[r.Key] = f.Float("limit_"+r.Key, r.Label, 0, 100_000, false)
			if f.Bool("wish_" + r.Key) {
				in.Wishes = append(in.Wishes, r.Key)
			}
		}
	}
	for _, t := range trialKinds {
		if f.Bool("trial_" + t.Value) {
			in.Trials = append(in.Trials, t.Value)
		}
	}
	for _, q := range strings.FieldsFunc(f.Text("questions", "Questions", 5000, false), func(r rune) bool { return r == '\n' || r == '\r' }) {
		if q = strings.TrimSpace(q); q != "" && !slices.Contains(in.Questions, q) {
			in.Questions = append(in.Questions, q)
		}
	}
	return submit(c, "rule_form", ruleForm(f, id), func() (string, string, error) {
		id, err := s.svc.SaveRuleSet(c.Actor(), id, in)
		return path("/rules/%d", id), "Rules saved. All designs are checked against them.", err
	})
}
