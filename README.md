# Shelf-Ready Packaging Designer

Configures display packs for a product and checks them against the rules of each retailer: size, weight,
visible front, opening, pallet and material. For brands and packaging teams that supply shops.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by unit tests and an automated
run through its pages, forms and API with test data. It has not been used in production, and its results have
not been compared with measured packs. Build and test samples before you order tools or board.

**No retailer's rules are included.** You enter them from the current document of your retailer, with its name
and date as the source. The rules of a retailer change, and only the retailer can tell you if a pack is accepted.

## Features

- **Rule sets for each retailer and product group:** 21 limits that are checked by calculation, your own yes
  or no questions, trials that must be passed, and the pallet. Each limit is required or only recommended.
- **Configurator:** tries every arrangement of the product up to 20 × 20 in 6 layers, also turned if the product
  allows it. It shows those that fit, with the least board or the most products on a pallet, and names
  the rules that ruled out the others.
- **Three styles:** case with a tear line, tray with hood, and tray with film.
- **Calculated for each design:** outer size, height on the shelf, visible front, gross weight, board, cost,
  days a pack lasts, pallet layer and layers, and the strength for the stack.
- **Advice with every broken rule,** such as how many products fit side by side or how low the front edge must be.
- **The same pack at other retailers:** see who else would accept it, and copy it for another rule set.
- **Trials** with real packs, with the number of packs tested and failed.
- **Approval** by the packaging manager. A design that breaks a rule needs the text of an exception.
- **Versions:** an approved design is locked. A new version replaces it when it is approved.
- **Changed rules:** approved designs that no longer meet them are listed on the dashboard, and rule sets with
  a review date in the past as well.
- **Specification sheet** with drawings for printing, a material report, and CSV exports.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later. There are no other dependencies.

    go run .

Open http://127.0.0.1:8125. On the first start, the console prints a setup code for creating the
administrator.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8125` | Address to listen on. Use `0.0.0.0:8125` to reach it from other computers |
| `DATA_DIR` | `data` | Folder for the database. Back it up, or use "Download backup" |
| `TLS_CERT`, `TLS_KEY` | empty | Certificate files for HTTPS |
| `COOKIE_SECURE` | empty | Set to `true` behind an HTTPS proxy |

## Set up

1. Replace the assumptions with values from your packaging supplier: clearance, glue flap, offcut, and how much
   strength a tear line costs.
2. Add board grades from the supplier's data sheet, and products with their measured size.
3. Enter the rules of a retailer. Name the document and set a date to ask for a newer one.
4. Open the configurator, choose an arrangement, and complete the design.
5. Answer the questions, record the trials, submit the design and approve it.

## Rules and formulas

- Width = products side by side × width + clearance + 2 × board thickness. Depth is the same with its own numbers.
- Height = layers × height + headroom + 4 × thickness for a case, 3 × for a tray with hood. A tray with
  film has the height of the products + 1 × thickness.
- Visible front = 1 − (front edge − board below the product) ÷ product height, for the lowest layer.
- Blank of a case = (2 × width + 2 × depth + glue flap) × (height + shorter side). A hood has half the flaps.
  A tray = (width + 2 × side) × (depth + side + front edge).
- Gross weight = products + board. Cost = blank ÷ (1 − offcut) × cost per m².
- Days = products in the pack ÷ units sold in a shop in a week × 7.
- Pallet layer = the best of all splits into two blocks, one with the packs along and one across, without overhang.
  Layers = the lower of the height and the weight limit.
- Strength = 5.87 × ECT × √(perimeter × thickness), the simplified McKee formula, less the loss of a tear line. It
  is divided by the weight on the lowest pack. A tray with film counts as zero, unless the products carry the stack.
- Values are compared with one decimal, as they are shown.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Dashboard | `/dashboard` | Viewer |
| Configurator | `/configure` | Viewer |
| Designs | `/designs` | Viewer |
| Retailer rules | `/rules` | Viewer |
| Products | `/products` | Viewer |
| Boards | `/boards` | Viewer |
| Material report | `/report` | Viewer |
| Assumptions | `/settings` | Packaging manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
| --- | --- |
| Viewer | Read everything and use the configurator |
| Packaging designer | Also manage products and designs, answer questions, record trials and submit |
| Packaging manager | Also manage retailer rules, boards and assumptions, and approve or reject |
| Administrator | Also manage users, API tokens, the audit trail and backups |

## API

An administrator creates tokens under "API tokens". A viewer token is enough, because the API changes nothing.

    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8125/api/v1/designs?state=approved"
    curl -H "Authorization: Bearer TOKEN" http://127.0.0.1:8125/api/v1/designs/3
    curl -H "Authorization: Bearer TOKEN" http://127.0.0.1:8125/api/v1/rules

    curl -X POST http://127.0.0.1:8125/api/v1/evaluate -H "Authorization: Bearer TOKEN" \
      -d '{"sku":"TIN-1","board":"E90","rules":2,"style":"hood","facings":3,"deep":4,"layers":2,"front_edge_mm":20,"side_mm":60}'

`evaluate` calculates a pack and checks it without storing it. `style` is `case`, `hood` or `film`, and `rules` is the
ID from the list of rules. More fields: `turned`, `steps`, `colours`, `barcodes`, `plastic`, `units_per_shop_week`.
Questions and trials are reported as open. A refused request answers 422 with an `error` text.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/designs` | Viewer |
| GET | `/api/v1/designs/{id}` | Viewer |
| GET | `/api/v1/rules` | Viewer |
| POST | `/api/v1/evaluate` | Viewer |
<!-- /endpoints -->

## Limits

- It is not a CAD program and makes no die lines. The drawings show the arrangement, not the cut.
- Products are treated as boxes. Round or tapered products may stand closer, and bags change their shape.
- The strength is an estimate for a new, dry pack. Moisture, storage time, print, hand holes and overhang lower
  it. Do not decide from it how high a stack may be: have packs tested.
- Tray blanks do not include corner glue flaps or locking tabs, so their board use is a little too low.
- Film, ink, glue, dividers and labels are not in the weight and cost.
- Barcodes and texts required by law are not checked.
- One pallet size for each rule set. Mixed pallets and displays on the floor are not covered.
- One server process per data folder. The database is held in memory, which suits one site.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
