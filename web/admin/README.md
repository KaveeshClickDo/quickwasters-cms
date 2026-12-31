# Admin (`/admin`)

The staff side of the CMS: pages drawn on the server with Go and templ, and HTMX for the modals, tabs and toasts. Plain `net/http`, no JavaScript framework.

## Access

Staff have one of four roles, and every admin address names the roles that may use it (`access.go`, with the groups in `auth/roles.go`):

| Role | Uses |
|---|---|
| `owner` | everything, with the staff accounts, the change log, Settings, the enquiries' CSV export and deleting an enquiry |
| `office` | the dashboard and the enquiry inbox: statuses, notes, price emails, the customers' photos, and the sending log |
| `writer` | the dashboard and the blog: posts and categories |
| `crew` | the dashboard only, until the gallery gives them photo uploads |

Every role has its own account page. Signed-out visitors are sent to `/admin/login?next=…`. A page the role doesn't include says so (403), and the sidebar and the dashboard show only what the role may use. An address can't be registered without its roles, and `TestEveryAddressNamesItsRoles` lists every one with them.

- Sign in at `/admin/login`, sign out with `POST /admin/logout`.
- Sign-in is limited to 10 tries per 15 minutes for each IP address and for each email address. 5 wrong passwords in a row lock the account for 15 minutes (`failed_logins`, `locked_until`), and the change log notes it; signing in forgets the count, and the owner can unlock. A wrong password, a disabled account and a locked one get the same message, which mentions the lock, and the password is checked either way, so neither the words nor the time say which.
- A sign-in is a random key in the `qw_admin` cookie (HttpOnly, SameSite=Lax, sent only to `/admin`, Secure outside development), and the `sessions` table keeps only the key's SHA-256. Every request looks the session up, so signing out, or a removed or disabled account, ends it at once. A sign-in lasts 12 hours.
- **Two-step login** for every account (`twostep.go`): the password opens only `/admin/two-step`, and the session opens the admin once that step is passed (`sessions.mfa_at`). The first time, it sets up an authenticator app: a QR code (drawn as SVG with `rsc.io/qr`) and the key to type instead, and the app's first code turns it on and shows 10 recovery codes once (kept as SHA-256 hashes). After that it takes a 6-digit code (RFC 6238: SHA-1, 30 seconds, one step either side for a clock a little off; a code's time step is used once) or a recovery code (once). Wrong codes count with wrong passwords towards the lock. The secret is encrypted with AES-256-GCM under `TOTP_KEY`, with the account's ID authenticated, so a copy of the database alone can't make codes. A password set from an emailed link still needs the second step. The sign-in is recorded in the change log at the second step.
- CSRF protection is the server-wide `http.CrossOriginProtection`: no tokens in forms.

Make an owner account, or make an existing account an owner again (enabled, unlocked, new password, two-step login to set up again: the way back for an owner who has lost their phone and their recovery codes), with:

```bash
go run . create-admin        # asks for email, name and password (never an argument)
```

The change log records it, with no account as who made it. Everyone else gets an account by invite, from the staff screen.

**Emailed links** set a password: an invite (7 days), or a reset (1 hour) from **Forgot your password?** on the sign-in page (`/admin/forgot`). That page answers the same for any address and emails the link afterwards, only to an enabled account with a password, at most 5 times an hour for an address (and 5 requests an hour from an IP address). The email holds the link with a random token
(`crypto/rand.Text`), and `user_tokens` keeps only its SHA-256; a new link replaces the account's unused one, and a
link works once (marked used in the same statement that checks it). The first visit, `/admin/invite/{token}`, moves the
token to a 30-minute cookie for `/admin/invite` (or `/admin/reset`) only (HttpOnly, SameSite=Lax) and redirects there, so the
token leaves the address bar and is never sent on as a Referer, as Django does with its reset links. A link that can't be used goes there too, without the cookie, to be told it has ended: no page is ever drawn at a token's address, as its own requests for stylesheets and scripts would send the address on as their Referer (nginx's Referrer-Policy keeps whole addresses within the site), and the website's nginx leaves those addresses out of its access log. The server's
request and panic logs write those addresses as `/admin/invite/…` and `/admin/reset/…` (`admin.LinkPaths`). Setting the
password signs the account out everywhere else, unlocks it, and signs it in on this device. Development sends no email,
so there the owner is shown an invite's link, and a reset's link goes to the development log.

In development, `go run ./tools/dev` sets up the owner login `owner@example.test` / `dev-owner-password` in the development
database at every start (see the main README).

## Pages

| Path | What |
|---|---|
| `/admin` | Dashboard: how many enquiries are new (linking to them) and the latest five, then how many posts, categories and staff accounts there are. The sidebar shows the number of new enquiries beside Enquiries on every page, on the icon when it's collapsed. When the forms' emails are waiting to be tried again, or couldn't be sent at all in the last week, it says so, linking to them |
| `/admin/blogs`, `/admin/blogs/new`, `/admin/blogs/{id}?tab=…` | Post list and editor. Tabs `details` (Quill), `image` and `seo`, each saved on its own. A new post is a draft; Publish asks for the date and time it goes out, in London time (now, unless changed): one that has passed puts it on the site, one to come schedules it. A published or scheduled post has Change date and Back to draft (which asks first). Preview (`/admin/blogs/{id}/preview`) shows a post as its page will look, with the site's header and footer and a note, to signed-in staff only, never cached or indexed. The list shows each post's status: Draft, Scheduled with its time, or Published with its date |
| `/admin/blog-categories` | Blog categories (modal CRUD). Each has a public page at `/category/{slug}/`. A category with posts (as their main category or another one) cannot be deleted |
| `/admin/enquiries` | The enquiry inbox: what the website's forms send, newest first, 50 to a page. Filters by status (spam only when it's chosen), by form, and by borough once an enquiry has one (from its postcode), and a search by reference, name, email, phone (however it was written), postcode, borough or any answer. On phones each enquiry is a card |
| `/admin/enquiries/export` | The CSV export of every enquiry the inbox's filter and search match, not only one page, for Excel: UTF-8 with a byte-order mark, London times, every answer, the number of files and any price sent. A cell a customer starts with `=`, `+`, `-`, `@`, a tab or a return gets a `'` first, so it can't run as a formula. The inbox's Export CSV link carries its filter |
| `/admin/enquiries/{number}` | An enquiry, by the reference people use for it: the customer's details with call and email links, every answer in the form's order, and the page it was sent from. One press moves it to another status (New, Price emailed, Booked, Done or Spam), and the change is noted with who made it. While it's spam, the status card says why, when the form gave a reason (a form that filled the spam trap arrives as spam). Notes are for the office: each keeps who wrote it and when, oldest first, and stays when that account goes. **Email price** (not on data requests) opens a ready reply: the office types the price in pounds and can change the words, the customer gets it by email (`services.SendPrice`, replies to the office's address), and the price, when it went and a note of who sent it are kept. A new enquiry moves to Price emailed; a booked or done one keeps its status. When the email can't be sent, nothing changes |
| `/admin/emails` | The sending log, for the office: every email kept about an enquiry, newest first, 50 to a page, with its kind, its subject (linking to the enquiry), who it went to, who sent it, and what became of it: sent, sending again (tried how often, and when next), not sent (why), or switched off on this server. Filters by status and by kind. A form's email (to the office, or the customer's confirmation) that couldn't be sent is tried again by the server for about a day; **Try again now**, here or on the enquiry's page (`POST /admin/enquiries/{number}/emails/{id}/retry`), brings its next try forward to the next half minute. Prices and replies a person sends aren't tried again: whoever sent one was told at once. On phones each email is a card |
| `/admin/enquiries/{number}/files/{id}`, `…/preview` | A photo or video the customer sent, from `PRIVATE_DIR`, for signed-in staff only: never cached, with a security policy that keeps the browser from running anything in it, and ranges so videos play from any point. `?download=1` downloads it; iPhones' HEIC photos, which browsers can't show, always download. A photo's preview is an upright WebP at most 1280 px wide without its metadata, made the first time it's opened (one at a time) and kept beside the photo |
| `/admin/staff` | The staff screen, for the owner: every account with its role, its status (active, invited with when the link ends, or disabled) and its last sign-in. **Invite someone** (name, email, role) makes an account with no password and emails the link; an account still waiting gets **Send a new invite**. Edit changes the name and role; disabling (after asking) signs the person out at once and ends their links; enabling unlocks too, and a locked account (until when, after 5 wrong passwords or codes) has **Unlock**. Whether two-step login is set up shows under the status; for a lost phone the owner can **reset** someone else's, which signs them out, ends their recovery codes, and has them set it up again. No one can disable themselves, and the last enabled owner keeps the role. On phones each account is a card |
| `/admin/account` | Your account, for everyone: your name; your password (the current one first, at least 12 characters, and it signs you out on your other devices); two-step login (since when, recovery codes left, and new recovery codes after your password, shown once); and the devices you're signed in on, with **Sign out the others** |
| `/admin/two-step` | The second step of signing in, after the password: setting up an authenticator app the first time, a code or a recovery code after that |
| `/admin/forgot` | Forgot your password?: the email address, then the same answer for any address |
| `/admin/reset/{token}`, `/admin/reset` | A reset's pages, signed out, as the invite's below |
| `/admin/invite/{token}`, `/admin/invite` | An invite's pages, signed out: the person chooses a password (twice), then is signed in. A used, ended or unknown link says it has ended |
| `/admin/change-log` | The change log, for the owner: who changed what and who signed in, newest first, 50 to a page, with the time, the person and the address it came from. Filters by person (every account, disabled ones too) and by kind: sign-ins and sign-outs, staff accounts, enquiries, blog posts, blog categories. A change links to what it was made to, unless it was deleted. On phones each change is a card |
| `/admin/settings` | Settings, for the owner: where the forms' emails go, one address or up to 5 (one a line, each checked, without repeats), kept in the database (`settings`) and written in the change log. Left empty, they go to the server's `CONTACT_TO_EMAIL`, which the page names. A customer who replies to the site's emails writes to the first address. **Send a test email** sends one to the saved addresses, to check they arrive, and says so where emails are switched off. The sender stays a server setting (`CONTACT_FROM_EMAIL`), as it must be on the domain the email service has verified |
| `/admin/enquiries/{number}/delete`, `DELETE /admin/enquiries/{number}` | Deletes an enquiry, for spam and tests, after asking: its files and their previews first, then its rows (notes and emails go with them). A file that can't be deleted keeps the whole enquiry |

## Conventions

- **Every change goes in the change log** once it has happened (`a.record` in `changelog.go`, the `audit_log` table): signing in and out; creating, saving, renaming and deleting posts and categories, a post's cover image and SEO fields, publishing, scheduling, changing its date and taking it back to draft; an enquiry's status, notes, emailed prices, an email tried again, exports and deleting; where the forms' emails go, and a test email sent; staff invites, name and role changes, disabling and enabling, a password set from a link or changed, signing out the other devices, a reset link emailed, an account locked by wrong passwords or codes or unlocked, two-step login set up or reset, new recovery codes, and a sign-in with a recovery code. An enquiry is named by its number only, and an export's search words, which can be a customer's name, are left out. A change that couldn't be recorded is in the server log, and the change stands.
- **Every write empties the public page cache** (`a.changed()`). Every save cleans rich text (bluemonday, `richtext`) before storing it, and the public pages clean it again when printing.
- **Images** go through `services.ImageUploader`: checked by content, turned upright, metadata removed, WebP variants written first. Replacing or deleting an image deletes the stored file and its variants (`storage.DeleteWithVariants`), only for addresses in our own storage.
- **Modal pages** use the generic `resource[M, D]` in `crud.go`. The DTO's `json` tags are the form field names, and `binding` tags validate them (`forms.go`). Editor tabs use `decodeTab`.
- **Repeatable rows** are named `name[i][field]`. The browser copies the form's `<template data-row-template>` (`static/admin-editor.js`), and the server draws rows with errors again.
- **Templates**: edit `views/*.templ`, then run `go tool templ generate -path web/admin/views` and commit the generated `*_templ.go` files.
- **Icons**: Lucide paths in `views/icons_gen.go`. To add one, add its name to `gen-icons.mjs` and run it against `lucide-react/dist/esm/icons`.
- **Colours**: the variables at the top of `static/admin.css`, in light and dark sets, take the website's palette (its greens, dark text and lines, and its footer's dark green for the sidebar). Change a colour there, not in a rule.
- **Password fields** use `PasswordField` (`views/ui.templ`): an eye button, shown by `static/admin.js`, shows and hides what was typed, and a form always sends its passwords as password fields.
- **Tests**: `admin_test.go` (the guard, slugs) runs everywhere. `admin_pg_test.go` runs every admin action against a real PostgreSQL in a transaction that is rolled back (`-tags=pg`, see the main README).
