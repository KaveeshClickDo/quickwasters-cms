# quickwasters-cms

The CMS behind quickwasters.co.uk, written in Go with PostgreSQL. It runs the staff admin (`/admin`), the blog pages,
the form endpoints (`/api/forms/…`), the blog's sitemap (`/sitemap-blog.xml`), `robots.txt`, the availability bar
and the redirects for old addresses. The rest of the site is plain files in `quickwasters-website`, served by nginx. nginx sends the CMS
every address it has no file for, so visitors never talk to the CMS directly.

## Run it (development)
Needs Go 1.27 and Docker. From this folder:

```
go run ./tools/dev
```

This one command starts PostgreSQL 18 in Docker (`compose.yaml`; production runs 18 too) and brings the database up
to date. If the blog is empty, it adds a made-up sample blog. Then it starts the CMS with development settings, on
port 8090.

As on the server, visitors reach the CMS through the website's nginx, which adds the website's shared parts (header,
footer and stylesheets) to the CMS's pages. Start it too, in `quickwasters-website`:

```
docker compose up
```

Then open:

- http://localhost:8080/blog/ for the blog, as visitors will see it: 16 sample posts over two pages and four
  categories, plus a draft and a post dated next week, which only the admin shows. Forms on the website's pages post
  to the CMS through the same nginx.
- http://localhost:8090/admin for the admin. Sign in with `owner@example.test` and `dev-owner-password`. The command
  sets up this login at every start, in the development database only.

`SITE_URL` is http://localhost:8080 in development, so canonical addresses, the sitemap and uploaded images point at
the website's nginx, as they will at the real address on the server. http://localhost:8090/blog/ shows the CMS on its
own: the pages carry the include lines for the website's parts, which only nginx fills in, so they show without the
header, footer and styles.

Stop the CMS with Ctrl+C, and run the command again after changing Go code. You stay signed in, because sign-ins are
kept in the database. PostgreSQL keeps running in Docker, with its data, until `docker compose stop`. To start
again from nothing:

```
go run ./tools/dev -reset              # a new database, no uploaded images, and the sample blog
go run ./tools/dev -reset -no-sample   # the same with an empty blog
```

In development:

- Emails are written to the log instead of being sent. The forms' emails go to made-up addresses
  (`office@example.test`, from `website@example.test`), so a form can be sent all the way through.
- Uploaded images go to `workspace/uploads/`, and the photos and videos sent with a quote to `workspace/private/`.
- The blog templates are read from `web/templates/` on every request, so a change shows when you reload the page.
- If `quickwasters-website` is next to this folder, its `site/` folder is `SITE_DIR`, so the admin refuses a post
  address that one of its pages has, as on the server.
- Quotes get no borough unless you start with `POSTCODES_IO_URL=https://api.postcodes.io go run ./tools/dev`. Each
  quote you send then asks postcodes.io for its postcode's borough.

Settings already in your environment are kept (`PAGE_CACHE=on go run ./tools/dev`), with three exceptions:

- The database is always the one in `compose.yaml`.
- The email key is always dropped, so nothing reaches a real email service.
- The image storage keys are always dropped, so nothing reaches real image storage.

The command writes only to a PostgreSQL named `quickwasters-dev`. Only `compose.yaml` gives a database that name, so a
real database reached through a tunnel on 127.0.0.1 is still refused.

The sample blog is in `db/devdata/`. Everything in it is made up. Customer data never goes on a development PC.

## Settings
Every setting is an environment variable, listed with what it does in `.env.example` and checked in
`config/config.go`. None has a default that points at a real service. In production (`ENV=prod`) the CMS refuses
to start without its form key (`JWT_SECRET`), email settings, a place for uploaded images (`UPLOADS_DIR`, a folder on the
server that the CMS serves at `/uploads/`, or a Google Cloud Storage bucket), the website's `site/` folder (`SITE_DIR`)
and the folder for customers' photos (`PRIVATE_DIR`, outside the website's folder). A test site can run with
`MAIL_OFF=1` instead of an email key: it sends no email at all, and writes each one to its log (never on the real site).
nginx sends a page from that folder before it asks the CMS, so the admin refuses a post address a page has, or one
the site uses itself (`/blog/`, `/admin/`). In production, the first owner account is made with
`quickwasters-cms create-admin`, which asks for an email, a name and a password.

## Folders
| Folder | What it is |
|---|---|
| `main.go`, `cmd/server/` | Start-up, routes and middleware; the `migrate`, `create-admin`, `import-blog` and `import-redirects` commands |
| `config/` | Reads and checks the settings |
| `web/` | The public side: blog list, category and post pages, the website's forms (`forms.go`), the blog's sitemap, `robots.txt`, the availability bar's part (`parts.go`), old addresses, 404 and error pages, with their SEO tags and structured data |
| `web/templates/` | The public page templates (`html/template`), in the old site's theme markup: `layout/` is shared, `pages/` has one file per page |
| `web/admin/` | The staff admin: templ and HTMX (see its README) |
| `repository/` | All database reads and writes; `fake/` is an in-memory copy for tests |
| `db/` | Connecting, migrations and the start-up checks. `migrations/` creates the tables, `queries/` holds the SQL, `sqlc/` the Go generated from both, `devdata/` the made-up sample blog for development |
| `auth/` | Passwords and sign-ins: a random key in a cookie only the admin gets, its hash in the `sessions` table, and the signed-in user; roles; two-step login (TOTP codes, the secrets sealed with AES-GCM, recovery codes) |
| `services/` | Enquiry emails and image uploads |
| `mail/`, `storage/`, `images/` | Sending email (Resend), storing files (Google Cloud Storage, or a folder in development), image sizes (WebP) |
| `postcodes/` | A postcode's borough, from postcodes.io |
| `indexnow/` | Tells search engines which pages changed (IndexNow): a queue, sent from its own goroutine |
| `cache/` | The in-memory page cache, emptied on every admin change |
| `httpx/` | Small HTTP helpers: middleware, route groups, the client IP behind nginx, rate limits |
| `richtext/` | Cleans the HTML written in the post editor |
| `blogimport/` | Moves the WordPress blog in: reads the export and the address map, rewrites each post, writes them |
| `redirectimport/` | Moves the old site's redirects in: reads the address map and WordPress's IDs, checks each leads to an address that stays, writes them |
| `compose.yaml`, `tools/dev/` | Development: PostgreSQL in Docker, and the command that sets up the database and runs the CMS (`go run ./tools/dev`) |
| `.github/` | CI (`workflows/ci.yml`) and Dependabot |
| `tools/parity/` | Compares the old and new sites address by address (status, redirects, SEO tags) |
| `tools/cover-copies/` | Made, once, the smaller copies of the covers moved from WordPress, which the website keeps for the blog's cards |
| `tools/querylist/`, `internal/querylist/` | Generates the list of queries the start-up check prepares |

## The website's forms
The contact (`/contact-us/`), quote (`/quote-price/`) and data request (`/privacy-policy/`) forms post to
`POST /api/forms/contact`, `/api/forms/quote` and `/api/forms/data-request`, with the pages' own field names
(`web/forms.go` lists each form's fields). Each post is checked again: required answers, lengths, email addresses,
UK phone numbers and postcodes, and the answers a list offers. A post that passes is kept as an enquiry (the
`enquiries` table, with every other answer in the form's order) before any email is sent, so nothing is lost if
sending fails. Then the office gets every answer by email, with replies going to the customer, and the customer gets a
copy with the enquiry's reference. Either email that can't be sent is kept as pending, and the server's sender
(`services.Outbox`) tries it again, a minute later and then less and less often, 8 tries over about 22 hours, until it
goes; the admin's sending log, `/admin/emails`, shows what became of each. The quote form's photos and videos are checked by their first bytes (phones' HEIC
photos and QuickTime videos included) and kept under random names in `PRIVATE_DIR`, in the order they were sent. Nothing public serves that folder: the
admin shows the files to signed-in staff. The office works the enquiries in the admin's inbox, `/admin/enquiries`
(`web/admin/README.md`).

A quote's borough comes from its postcode, through postcodes.io (`POSTCODES_IO_URL`, `postcodes/`). Before the quote is
kept, the CMS sends the postcode, and nothing else, and waits 2 seconds at most. A postcode it doesn't know, a slow or
failed lookup, or no setting leaves the borough empty, and the quote goes on as usual. Northern Ireland's postcodes
(BT) are never sent, as their data is free for non-commercial use only. The office's email and the inbox show the
borough, and the inbox filters by it. For a London postcode it is the borough; elsewhere, the council area. A postcode
that a boundary splits counts in the area of its centre. The data is the ONS Postcode Directory, used under the OS
OpenData licence: Contains OS data © Crown copyright and database right; Contains Royal Mail data © Royal Mail
copyright and database right; Contains National Statistics data © Crown copyright and database right.

Against spam: a limit of 5 forms per 10 minutes from one address, a time stamp the CMS signs (a form sent back sooner
than 3 seconds after its page was drawn, or later than a day, is refused), and a trap: a field people leave empty and
bots fill in, `qw-extra`, which the website keeps out of the page's layout so that autofill doesn't fill it either. A
form that fills the trap and passes the other checks is kept with the status Spam and its reason, and no email goes
out for it, to the office or to the address in the form. Its visitor sees what any visitor sees, reference included,
and one log line names the form and the reference. The office finds it under the inbox's Spam filter and can move it
to New. The pages are static files, so nginx writes the stamp into each form as it sends the page: the website's forms
include `GET /api/forms/stamp` (server-side includes).

## The public pages
The blog, its 404 page and the form replies are in the new design (its blog pages): a photo banner under the header,
then on the blog the category buttons, the search, the post cards and page numbers, and a sidebar with the
categories, a quote card and the newest posts. The layout (`web/templates/layout/layout.html`) prints include lines
for the website's parts, which nginx fills in: `head.html` (the design's fonts and styles, and the blog's script)
and `schema.html` in the head, then `header.html`, the page in `<main id="qw-main">` (where the header's "Skip to
main content" link goes), and `footer.html`. The pages add `blog-banner.html`, the banner's photo; the blog's
sidebar `blog-sidebar.html`, the quote card; and a post `blog-quote.html`, the quote box under it. The parts are
files of `quickwasters-website` and are edited there, with the blog's styles (`site/assets/css/blog.css`). The
icons are the design's, in `web/icons.go`.

The blog's search is at `/blog/?s=words`, the address WordPress used: posts whose title, summary or text holds
every word, newest first, with page numbers (`/blog/page/2/?s=words`). Its pages are kept out of search engines
and out of the page cache.

Each page writes its own search tags:
- titles such as `Blog - Quick Wasters` and `Blog - Page 2 - Quick Wasters`; a post or category uses its own SEO title
  and description when it has one (a title ending in the old spelling, "- Quickwasters", is spelled the site's way);
- `max-image-preview:large` for pages search engines may show, and `noindex` for posts marked "hide from Google",
  categories with no posts, searches, the 404 page and the form replies;
- structured data (JSON-LD): BlogPosting on a post, CollectionPage on `/blog/` and the categories, SearchResultsPage
  on a search, and a
  BreadcrumbList. They point to the business and the website by id (`https://www.quickwasters.co.uk/#organization`
  and `…/#website`), which the website's `schema.html` describes. Schema pasted into a post isn't printed.

`/blog/` shows 12 posts a page and a category 10, as the old site did, so the old list addresses
(`/category/recycling/page/3/`) keep their posts.

A card's picture, and the sidebar's, comes in the size it's shown at (`cardset`): a picture the CMS stores, by its
WebP variants; a cover moved from WordPress, a file of the website, by the copies made of it once at 640 and 1080
pixels (`tools/cover-copies`, kept in the website next to each cover), while both are there. A cover with none (a small
JPEG already) loads as it is, and a post's own page keeps its cover in full.

The gallery (`/gallery/`, then `/gallery/page/2/`) shows the published jobs from the admin's gallery, newest first, 12
a page, in the blog's look with its banner and the quote box: each job's before and after photos, labelled, with what
the job was and the area, in words for screen readers and search engines too ("Before: Garden clearance in Camden").
The photos come as their WebP copies, each named in the srcset by the width it really has, so a narrow photo isn't
offered as a wide one. While no job is published the gallery is a 404 and out of the sitemap, so no empty page is
offered to search engines; the website's footer links to it once there are jobs. Its structured data is a
CollectionPage with its BreadcrumbList, and its share picture the newest job's after photo. No post or redirect may
start at its address.

The blog's sitemap (`/sitemap-blog.xml`) lists `/blog/`, the gallery once it has jobs, every published post not hidden from Google, and every
category with a published post, each with the date and time its content last changed (`/blog/` and a category: their
newest post). The website's `/sitemap.xml` lists it next to the sitemap of the website's own pages. `robots.txt` lets
crawlers read everything but `/api/` and names `/sitemap.xml`. The owner's AI switches in Settings add one group per
bot that shuts it out: AI training off for GPTBot, ClaudeBot, Google-Extended, Applebot-Extended and CCBot, AI search
off for OAI-SearchBot, Claude-SearchBot and PerplexityBot (`web.Robots`). Both are on at first, as before. The bots that
fetch a page because a person asked are never shut out. When the switches can't be read, both count as on, as nginx's
saved copy of `robots.txt` (the website's `site/errors/robots.txt`) has it.

The gallery's photos of jobs are uploaded in the admin (`/admin/gallery`): the crew upload them from a phone, and each
waits as a draft until the office or the owner checks it and publishes it. They're kept like the blog's pictures, in
the `media` table and the public store (`public/images/gallery/`), upright, without their metadata, with their WebP
copies.

The availability bar (`/parts/availability.html`) is a line such as "Next slot: today 2pm to 4pm" that the office or
the owner puts up in the admin until a time they choose. The website's header part includes it, so nginx asks the CMS
for it with each page; nginx keeps the address to itself, so it can't be opened from outside. While the bar is up the
answer is the line, and otherwise empty, so the bar goes by itself on time, with nothing to clear. When the CMS can't
answer, the page shows no bar.

A post is a draft until it's published, at a date and time in London time: one that has passed puts it on the site,
one to come schedules it. A draft or scheduled post is nowhere on the site, not even in the sitemap. Once a minute
the CMS looks for scheduled posts whose time has come and empties the page cache, so they appear within a minute.

With `INDEXNOW_KEY` set, the CMS tells search engines when a post's pages change, through IndexNow (`indexnow/`):
when it goes on the site or comes off, and when its words, address, category, cover, or search title or description
change. Each notice names the post's address, `/blog/` and its categories' pages, and goes to api.indexnow.org, which
passes it to Bing and every other search engine taking part (Google isn't one; it reads the sitemap). Notices are
queued and sent from their own goroutine, so a save never waits for them: 30 seconds after a change, so saves made
together go as one; an address at most once every 5 minutes; nothing for 10 minutes, or as long as IndexNow asks,
after "too many requests"; and a refused notice is logged, not sent again. The key is served at `/{key}.txt`, which
nginx sends to the CMS. A test site sets no key, so it sends nothing.

## Old addresses
nginx sends the CMS every address the website has no file for. When the CMS has no page there, it sends an old
address on in one hop before it shows the 404 page (`web/redirects.go`), in this order:
- a switched-on rule from the `redirects` table, matched as written, then in any case. Each use adds to the rule's
  hit count. WordPress's addresses by ID (`/?p=12`, `/?page_id=7`, `/?cat=3`, `/blog/?p=12`) are rules too, found
  by the one parameter, so tracking parameters don't stop a match;
- tags, authors and feeds (`/tag/…`, `/author/…`, `…/feed/`) answer 410, gone for good;
- a page written another way gets a 301 to it: without its final slash (`/blog`), in capitals (`/House-Clearance/`),
  or a post under `/blog/` (`/blog/post-name/`). Only when the page is there: a post, a list page, or a page of the
  website, found in `SITE_DIR`.

The owner sees and changes the rules in the admin's Redirects (`web/admin/README.md`), with their hits and last hit.

## Generated code
The generated Go is committed. After changing an `.sql` file in `db/queries/` or `db/migrations/`, run:

```
go generate ./db/...
```

After changing a `.templ` file in `web/admin/views/`, run:

```
go tool templ generate -path web/admin/views
```

sqlc, templ and goose are Go tools pinned in `go.mod` (`go tool …`), so nothing else needs installing. The generated
files name the sqlc or templ version that wrote them, so an update to either (Dependabot's too) needs both commands
run and their output committed on the same branch; CI fails until then.

## Database changes
The tables are made by the goose migrations in `db/migrations/` (`00001_users.sql`, …), each with an Up and a Down
part. They are built into the program, and `go run ./tools/dev` applies any new ones at every start. Elsewhere:

```
go run . migrate          # apply the migrations the database doesn't have yet
go run . migrate status   # list them all, and when each was applied
```

The server refuses to start while a migration is missing, and checks at start-up that every query matches the
tables. To change the database, add the next numbered file (until the first production deploy, the existing files
may still be edited, and development databases rebuilt with `go run ./tools/dev -reset`). Then run
`go generate ./db/...`.

## Moving the WordPress blog in
`import-blog` writes the live blog into the database: its posts, their categories and the SEO fields the pages show.
It reads two files made outside this repo from the live site's public data: the blog export (JSON) and the address
map (CSV, with `old_address`, `action` and `new_address` columns).

```
go run . import-blog -links url-map.csv -dry-run blog-export.json   # rewrite every post and report; nothing is written
go run . import-blog -links url-map.csv blog-export.json            # write them
```

What it does to each post (package `blogimport`):
- Links to the site follow the address map. A link to an address that redirects goes to the new address, a link to
  one that is gone is removed with its words kept, and the rest become root-relative. Image addresses become
  root-relative too: the images are the website's files, at their WordPress paths.
- The quote box that 20 posts carried is removed (the blog pages show their own), and so is schema pasted into the
  text. Of the classes, only WordPress's image placement ones stay. The text is then cleaned as the editor's save
  cleans it.
- The brand is spelled "Quick Wasters" in its text, title, SEO fields and picture descriptions, as on the website's
  pages (and in the categories); addresses and handles keep the old spelling (`@Quickwasters_uk`).
- A long dash "—" becomes a spaced hyphen, in the text, titles, SEO fields and categories, as on the website's pages.
- If a post's words would change in any other way, it stops and writes nothing.

Posts are published with their WordPress dates, and their last change is WordPress's modified date. A post or
category whose address is already in the CMS is updated, so it can run again with a newer export. Nothing is deleted.

## Moving the redirects in
`import-redirects` writes the old site's redirects into the `redirects` table. It reads two files made outside this
repo: the address map (the same CSV as the blog import, with `old_address`, `kind`, `action`, `new_address` and
`served_by` columns) and WordPress's IDs (CSV, with `id`, `type` and `address` columns).

```
go run . import-redirects -ids wordpress-ids.csv -dry-run url-map.csv   # check the list and report; nothing is written
go run . import-redirects -ids wordpress-ids.csv url-map.csv            # write it
```

What it writes (package `redirectimport`), all as 301s:
- the map's rows served by `cms (redirect rule)`: the Redirection plugin's rules, old pages and other old
  addresses, WordPress's sitemaps, and lost addresses that pages linked to;
- for each WordPress ID, the addresses WordPress answered for it: `/?p=N` and `/blog/?p=N` for a post, `/?page_id=N`
  and `/?p=N` for a page, `/?cat=N` for a category.

Each one must lead to an address that stays on the new site, in one hop, and none may start at one. An ID whose
item is at an old address goes straight to where that address leads now. Anything else stops it before it writes. A
row already in the table is brought back to the map's address and keeps whether it is switched on and its hits;
rows the map doesn't have are left as they are. The CMS answers old addresses from this table (above).

## Deploying to the server
`deploy/deploy.sh` builds the CMS for the server and deploys it, from this PC (Git Bash, with git, Go and ssh):

```
deploy/deploy.sh --dry-run          # build and print what would run on the server; nothing changes
deploy/deploy.sh                    # build and deploy origin/main
deploy/deploy.sh <commit>           # another commit
deploy/deploy.sh --upload           # send the program from this PC, not CI's build of it
deploy/deploy.sh --rollback         # go back to the release before
```

The SSH login is in `deploy/deploy.env`, which git leaves out (`deploy.env.example`). The program is built from a
clean copy of the commit, as one static Linux file with its migrations and page templates inside, with the commit's
`deploy/build.sh`, as CI builds it: the same commit and Go version give the same bytes on any computer.

The program doesn't cross this PC's connection. CI puts its build of each commit of `main` on the pre-release
`main-builds` (see "Checks"), so the commit is built here with the Go version CI used, and the server downloads CI's
build, which goes on only if its sha256 is the same as this build's; if not, the deploy stops and nothing changes. If
GitHub has no build of the commit (one that isn't on `main`, or CI still running), this PC can't get that Go version,
or the server can't download the program, it's sent from this PC instead, as `--upload` always does.

Either way, the program goes into a new release folder on the server (`/srv/qw/cms/releases/`). The `current` link
moves to it and its migrations run (`qw-cms migrate`); if they fail, the link moves back and the running CMS is never
touched. Then the service restarts and `/healthz` must answer within 20 seconds, or the release before comes back.
Migrations only go forward, so each is written to leave the release before working. The last 5 releases are kept.

On the server: `deploy/quickwasters-cms.service` runs the CMS as its own user (`qwcms`), with its settings in
`/etc/quickwasters/cms.env` and write access to `/srv/qw/data` only (uploads and customers' files);
`deploy/qw-cms` runs the CMS's own commands with those settings (`qw-cms migrate`, `qw-cms create-admin`); and
`deploy/qw-cms.sudoers` is all the deploy user may run as root: the migrations, and restarting the service. To try
the script without the server, `DEPLOY_STANDIN=<container>` runs its server side in a local container instead of
over ssh.

## Checks
```
gofmt -l .
go vet ./...
go test ./...
```

The database tests run against the development database, so start it first: `go run ./tools/dev`, or only the
database with `docker compose up --detach --wait`. They bring it up to date, and each test works inside a transaction
that is rolled back, so the sample blog stays as it was. The migration, sample blog and blog import tests each make a
database of their own and drop it afterwards, so the PostgreSQL user must be allowed to create databases (the one in
`compose.yaml` is):

```
TEST_DATABASE_URL='postgres://qw:qw-dev@127.0.0.1:5432/qw?sslmode=disable' go test -tags=pg ./...
```

CI (`.github/workflows/ci.yml`) runs on every pull request and every push to `main`. It starts the database from
`compose.yaml`, as in development, then runs these checks in order:

1. A secret scan of every commit (gitleaks, with the exceptions in `.gitleaks.toml`).
2. gofmt.
3. A check that the generated code is up to date.
4. The build, with `deploy/build.sh` as the deploy builds it. The program's sha256 and Go version are noted on the run.
5. vet.
6. staticcheck.
7. The migrations, run with the built program.
8. Every test, with the race detector. The database tests run on PostgreSQL 18, and no test may be skipped.
9. `sqlc vet`.
10. govulncheck.

After a push to `main` passes them, a second job builds the program again, which must give the same sha256, and puts
it on the pre-release `main-builds`: the program as `quickwasters-cms-<commit>`, and the Go version it was built with
as `quickwasters-cms-<commit>.go-version`. The newest 10 builds are kept. It's the only job that may write to the
repo, and it runs only on `main`.

staticcheck, govulncheck and gitleaks aren't in `go.mod`. The CI file runs each one at a fixed version with `go run`,
and the same command works on your PC. Dependabot (`.github/dependabot.yml`) suggests updates every week for the Go
modules (all in one pull request), the GitHub actions and the PostgreSQL image in `compose.yaml`, which CI uses too.
It keeps PostgreSQL on the major version production runs (18) and offers only its minor releases; a new major version
is moved to by hand, when the server's database moves to it. The versions in those `go run` lines are updated by hand.

## Rules
- The browser gets plain HTML, CSS and JavaScript, with HTMX for forms and the admin. No JavaScript frameworks.
- No new library without a reason and the team's agreement.
- No secrets in git, and no customer data anywhere in this repo.
- Times are stored in UTC and shown in London time; prices are in pounds.
