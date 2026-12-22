package handlers

import (
	"net/url"
	"strconv"
	"strings"

	"zenvosoft.com/shelf-ready-packaging-designer/internal/domain"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/fault"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/web"
)

var (
	styles = []web.Option{{Value: domain.CaseTear, Label: "Case with tear line"}, {Value: domain.TrayHood, Label: "Tray with hood"}, {Value: domain.TrayFilm, Label: "Tray with film"}}
	states = []web.Option{
		{Value: domain.Draft, Label: "Draft"}, {Value: domain.Submitted, Label: "To be approved"}, {Value: domain.Approved, Label: "Approved"}, {Value: domain.Rejected, Label: "Rejected"},
		{Value: "problem", Label: "Breaks a rule"}, {Value: domain.Replaced, Label: "Replaced"}, {Value: "all", Label: "All versions"},
	}
	trialKinds = []web.Option{
		{Value: domain.TrialOpening, Label: "Opening by hand"}, {Value: domain.TrialShelf, Label: "Placing on the shelf"}, {Value: domain.TrialTransport, Label: "Transport"}, {Value: domain.TrialPressure, Label: "Compression test"},
	}
	orders = []web.Option{{Value: "board", Label: "Least board for a product"}, {Value: "pallet", Label: "Most products on a pallet"}}
)

func queryInt(c *web.Ctx, name string) int64 {
	n, err := strconv.ParseInt(c.Query(name), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// options collects the choices of the design forms.
func (s *server) options(activeOnly bool) (map[string][]web.Option, error) {
	out := map[string][]web.Option{"style": styles, "order": orders, "trial": trialKinds, "state": states}
	products, err := s.svc.Products("", activeOnly)
	if err != nil {
		return nil, err
	}
	for _, p := range products {
		out["product"] = append(out["product"], web.Option{Value: web.IDString(p.ID), Label: p.Label()})
	}
	boards, err := s.svc.Boards(activeOnly)
	if err != nil {
		return nil, err
	}
	for _, b := range boards {
		out["board"] = append(out["board"], web.Option{Value: web.IDString(b.ID), Label: b.Label()})
	}
	rules, err := s.svc.RuleSets("", activeOnly)
	for _, r := range rules {
		out["rules"] = append(out["rules"], web.Option{Value: web.IDString(r.ID), Label: r.Label()})
	}
	return out, err
}

func filter(c *web.Ctx) domain.DesignFilter {
	return domain.DesignFilter{Q: c.Query("q"), State: c.Query("state"), RuleSet: queryInt(c, "rules"), Product: queryInt(c, "product")}
}

func (s *server) designList(c *web.Ctx) error {
	rows, err := s.svc.Designs(filter(c))
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q", "state", "rules", "product"), Export: exportLink(c, "/designs/export.csv")}
	if d.Opt, err = s.options(false); err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("designs", "Designs", d)
}

func (s *server) designExport(c *web.Ctx) error {
	rows, err := s.svc.Designs(filter(c))
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, d := range rows {
		out = append(out, []string{
			whole(d.ID), d.Name, whole(d.Version), d.StatusText(), d.Product.SKU, d.Product.Name, d.Rules.Label(), d.Board.Code, d.StyleText(), whole(d.Facings), whole(d.Deep), whole(d.Layers), whole(d.R.Units),
			tenth(d.R.Width), tenth(d.R.Depth), tenth(d.R.Height), tenth(d.R.Gross), tenth(d.R.Visible), tenth(d.R.BoardG), whole(d.R.PalletPacks), whole(int64(d.Fails)), whole(int64(d.Waiting)),
		})
	}
	return c.CSV("designs.csv", []string{
		"id", "design", "version", "status", "sku", "product", "retailer", "board", "style", "facings", "deep", "layers", "units",
		"width_mm", "depth_mm", "height_mm", "gross_kg", "visible_percent", "board_g", "packs_per_pallet", "rules_broken", "points_open",
	}, out)
}

var designFields = []string{"name", "product_id", "rule_set_id", "board_id", "style", "facings", "deep", "layers", "turned", "lip", "wall", "steps", "colours", "barcodes", "plastic", "sales", "shops"}

func readDesign(f *web.Form) domain.Design {
	return domain.Design{
		Name: f.Text("name", "Name", 80, true), ProductID: f.ID("product_id", "Product", true), RuleSetID: f.ID("rule_set_id", "Rules", true), BoardID: f.ID("board_id", "Board", true),
		Style: f.Choice("style", "Style", styles, true), Facings: f.Int("facings", "Side by side", 1, 100, true), Deep: f.Int("deep", "One behind the other", 1, 100, true), Layers: f.Int("layers", "Layers", 1, 20, true),
		Turned: f.Bool("turned"), Lip: f.Float("lip", "Front edge", 0, 2000, false), Wall: f.Float("wall", "Sides", 0, 5000, false), Steps: f.Int("steps", "Steps", 0, 50, false),
		Colours: f.Int("colours", "Colours", 0, 20, false), Barcodes: f.Int("barcodes", "Barcodes", 0, 6, false), Plastic: f.Bool("plastic"),
		Sales: f.Float("sales", "Sales", 0, 1_000_000, false), Shops: f.Int("shops", "Shops", 0, 1_000_000, false),
	}
}

func (s *server) designForm(f *web.Form, id int64) (editPage, error) {
	d := editPage{F: f, Title: "Add design", Action: "/designs/new", Back: "/designs", New: true}
	if id != 0 {
		d.Title, d.Action, d.Back, d.New = "Edit design", path("/designs/%d/edit", id), path("/designs/%d", id), false
	}
	var err error
	d.Opt, err = s.options(d.New)
	return d, err
}

func (s *server) designNew(c *web.Ctx) error {
	d, err := s.designForm(query(c, designFields...), 0)
	if err != nil {
		return err
	}
	return c.Render("design_form", d.Title, d)
}

func (s *server) designCreate(c *web.Ctx) error { return s.designStore(c, 0) }

func (s *server) designUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.designStore(c, id)
}

func (s *server) designStore(c *web.Ctx, id int64) error {
	f := c.Form()
	in := readDesign(f)
	d, err := s.designForm(f, id)
	if err != nil {
		return err
	}
	return submit(c, "design_form", d, func() (string, string, error) {
		id, err := s.svc.SaveDesign(c.Actor(), id, in)
		return path("/designs/%d", id), "Design saved and checked.", err
	})
}

func (s *server) designEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.DesignByID(id)
	if err != nil {
		return err
	}
	d, err := s.designForm(web.NewForm(designValues(v.Design)), id)
	if err != nil {
		return err
	}
	return c.Render("design_form", d.Title, d)
}

func designValues(d domain.Design) map[string]string {
	return map[string]string{
		"name": d.Name, "product_id": web.IDString(d.ProductID), "rule_set_id": web.IDString(d.RuleSetID), "board_id": web.IDString(d.BoardID), "style": d.Style,
		"facings": whole(d.Facings), "deep": whole(d.Deep), "layers": whole(d.Layers), "turned": web.Checked(d.Turned), "lip": web.FormatFloat(d.Lip), "wall": web.FormatFloat(d.Wall),
		"steps": whole(d.Steps), "colours": whole(d.Colours), "barcodes": whole(d.Barcodes), "plastic": web.Checked(d.Plastic), "sales": web.FormatFloat(d.Sales), "shops": whole(d.Shops),
	}
}

type designPage struct {
	domain.DesignView
	Currency string
	F        *web.Form
	Opt      map[string][]web.Option
}

// LipTop and WallTop are the upper edges of the tray in the front view.
func (d designPage) LipTop() float64 { return d.R.ShelfHeight - d.Lip }

// WallTop is the upper edge of the back.
func (d designPage) WallTop() float64 { return d.R.ShelfHeight - d.Wall }

// Plus adds a margin for the drawings.
func (d designPage) Plus(a, b float64) float64 { return a + b }

// Question is a question of the retailer with its answer.
type Question struct {
	No   int
	Text string
	Yes  bool
}

// Questions are numbered for the form.
func (d designPage) Questions() (out []Question) {
	for i, q := range d.Rules.Questions {
		out = append(out, Question{i + 1, q, d.Answers[q]})
	}
	return out
}

func (s *server) designPage(c *web.Ctx) (d designPage, err error) {
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	if d.DesignView, err = s.svc.DesignByID(id); err != nil {
		return d, err
	}
	cfg, err := s.svc.Settings()
	if err != nil {
		return d, err
	}
	d.Currency = cfg.Currency
	d.F = web.NewForm(map[string]string{"date": web.FormatDate(domain.Today())})
	d.Opt, err = s.options(true)
	return d, err
}

func (s *server) designView(c *web.Ctx) error {
	d, err := s.designPage(c)
	if err != nil {
		return err
	}
	return c.Render("design", d.Name, d)
}

func (s *server) designSheet(c *web.Ctx) error {
	d, err := s.designPage(c)
	if err != nil {
		return err
	}
	return c.Render("sheet", "Specification "+d.Name, d)
}

func (s *server) designAnswers(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	var yes []int64
	for name := range f.Values {
		no, found := strings.CutPrefix(name, "yes_")
		if n, err := strconv.ParseInt(no, 10, 64); found && err == nil && f.Bool(name) {
			yes = append(yes, n)
		}
	}
	return path("/designs/%d", id), "Answers saved.", func() error { return s.svc.Answer(c.Actor(), id, yes) }
}

func (s *server) designSubmit(c *web.Ctx, _ *web.Form, id int64) (string, string, func() error) {
	return path("/designs/%d", id), "The design waits for approval.", func() error { return s.svc.Submit(c.Actor(), id) }
}

func (s *server) designDecide(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	to, note := f.Get("to"), f.Text("note", "Note", 500, false)
	message := "The design is approved."
	if to == "reject" {
		message = "The design is rejected."
	} else if to != "approve" {
		f.Fail("to", "Choose approve or reject.")
	}
	return path("/designs/%d", id), message, func() error { return s.svc.Decide(c.Actor(), id, to == "approve", note) }
}

func (s *server) designCopy(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	rules := f.ID("rule_set_id", "Rules", false)
	if err := formFault(f); err != nil {
		return err
	}
	next, err := s.svc.Copy(c.Actor(), id, rules)
	if err != nil {
		return err
	}
	return c.Redirect(path("/designs/%d", next), "ok", "This is the new draft. Change it, then submit it.")
}

func (s *server) trialAdd(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	in := domain.Trial{
		DesignID: id, Kind: f.Choice("kind", "Kind", trialKinds, true), Date: f.Date("date", "Date", true), Packs: f.Int("packs", "Packs", 1, 100_000, true), Failed: f.Int("failed", "Failed packs", 0, 100_000, false),
		Passed: f.Get("result") == "pass", Note: f.Text("note", "Note", 500, false),
	}
	return path("/designs/%d", id), "Trial recorded.", func() error { return s.svc.AddTrial(c.Actor(), in) }
}

type configurePage struct {
	F    *web.Form
	Opt  map[string][]web.Option
	Done bool
	S    domain.Suggestion
	Rows []configureRow
}

type configureRow struct {
	domain.Option
	Link string // opens the form of a design with these values
}

func (s *server) configure(c *web.Ctx) error {
	names := []string{"product_id", "rule_set_id", "board_id", "style", "lip", "wall", "plastic", "sales", "shops", "order"}
	d := configurePage{F: query(c, names...)}
	var err error
	if d.Opt, err = s.options(true); err != nil {
		return err
	}
	if c.Query("product_id") == "" && c.Query("rule_set_id") == "" {
		return c.Render("configure", "Configurator", d)
	}
	f := d.F
	base := domain.Design{
		ProductID: f.ID("product_id", "Product", true), RuleSetID: f.ID("rule_set_id", "Rules", true), BoardID: f.ID("board_id", "Board", true), Style: f.Choice("style", "Style", styles, true),
		Lip: f.Float("lip", "Front edge", 0, 2000, false), Wall: f.Float("wall", "Sides", 0, 5000, false), Plastic: f.Bool("plastic"), Sales: f.Float("sales", "Sales", 0, 1_000_000, false), Shops: f.Int("shops", "Shops", 0, 1_000_000, false),
	}
	if f.OK() {
		d.S, err = s.svc.Configure(base, f.Get("order") == "pallet")
		if _, refused := fault.As(err); refused {
			f.Absorb(err)
		} else if err != nil {
			return err
		}
	}
	if !f.OK() {
		return c.RenderInvalid("configure", "Configurator", d)
	}
	d.Done = true
	for _, o := range d.S.Options {
		v := url.Values{}
		for _, n := range names[:len(names)-1] {
			v.Set(n, f.Get(n))
		}
		v.Set("facings", whole(o.Facings))
		v.Set("deep", whole(o.Deep))
		v.Set("layers", whole(o.Layers))
		if o.Turned {
			v.Set("turned", "on")
		}
		d.Rows = append(d.Rows, configureRow{o, "/designs/new?" + v.Encode()})
	}
	return c.Render("configure", "Configurator", d)
}
