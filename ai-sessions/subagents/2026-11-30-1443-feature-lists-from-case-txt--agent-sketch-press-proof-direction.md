# Subagent: Sketch Press Proof direction

- Parent session: [2026-11-30-1443-feature-lists-from-case-txt](../2026-11-30-1443-feature-lists-from-case-txt.md)


## 👤 User

You are writing two static HTML design sketches for one visual direction of a web app. Work in ~/Code/case-studies/insider-smart-campaign-composer.

First read these files fully: `.impeccable/mocks/decision/_brief.md` (product, exact screen content, synthetic data, and sketch rules — follow them strictly), and `~/.claude/skills/impeccable/reference/craft-floor.md` (quality floor and bans).

Write exactly two files:
1. `.impeccable/mocks/decision/model-pick.html` — Screen 1, Content review.
2. `.impeccable/mocks/decision/model-pick-dashboard.html` — Screen 2, Live dashboard.
Each: self-contained, inline CSS, no JavaScript, only Google Fonts fetched, fixed 1440×900 with overflow hidden, under 200 lines, all content from the brief.

DIRECTION: "Press Proof" — the world of prepress proof sheets (crop marks, registration targets, the CMYK process colour bar, proofreader's margin marks in red pen, the "OK to print" sign-off stamp). Operate mode: the screen must read first as a polished working SaaS product (standard top/side nav, buttons, tabs, tables). The world lends ONLY type, palette, density and ONE signature move; never its layout or a costume. Crop marks appear ONLY on content tiles, nowhere else.
- Palette: white ground #FFFFFF, key black #111111 for text and the shell (a black top bar or rail is fine), process cyan #0093D0 = SMS channel, process magenta #D6007A = Email channel, process yellow #FFD400 used only as a highlighter for warnings/near-limit, proofreader red #D7261E for failures and the breaker. Light grey #EEF0F2 for quiet fills.
- Type: "Public Sans" (Google Fonts) for UI; "Red Hat Mono" only for measurements (character counters, rates, timestamps). Tabular numerals.
- Signature move: each content piece is a proof tile with thin corner crop marks; check results appear as proofreader's marks in the tile margin (a red strike and margin note "Subject 86/80 — over by 6, shorten" on Email · EN · B; a yellow highlighter note "157/160 near limit" on SMS · TR · B; a small cyan/magenta channel registration mark on each tile). A thin CMYK process colour bar across the top of the content area doubles as the review progress strip (segments for passed / streaming / needs edit, with labels). The approval panel ends with a stamp-shaped "OK to send" area that is greyed out, with the reason "1 piece needs edit · 1 still writing".
- Dashboard: the process colour bar becomes the live progress strip per channel (cyan SMS, magenta Email segments for delivered / sent / queued / retrying / failed, labelled), the email breaker state marked as a red proofreader's note "Breaker open since 10:02:41 — provider 503, retest 10:03:11", a throughput chart (SVG lines, cyan and magenta) with the breaker onset marked, counts table, A/B comparison with group sizes, failed recipients with Retry selected / Export CSV, Pause / Cancel in the header.
Quality bar: aligned grid, consistent spacing, real type scale, clear hierarchy; as clean as the best SaaS in the category and more distinctive. No eyebrow labels above headings, no hero-metric template, no nested cards, no thick coloured left borders, no hard offset shadows. Status words accompany colours. Theme ::selection and :focus-visible from the palette.
When done, reply with just the two file paths and one line on anything you could not fit.

**🔧 Read**

`~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/_brief.md`
<details><summary>Result</summary>

```
1	# Mock brief (shared by every direction)
2	
3	Product: **Smart Campaign Composer** (short name "SCC"). A CRM marketer writes a campaign brief in plain
4	language; Claude proposes a plan (segment, channels, schedule, A/B variants) and writes SMS + email
5	content per channel × language × variant; the marketer reviews, edits, approves; the system sends via a
6	queue (100 msg/s per channel, retries, quiet hours, circuit breaker) and shows delivery live.
7	Desktop web app, light working environment (office, daytime). Operate mode: it must read as a working
8	product of its category first; the direction's world only lends type, palette, density and ONE
9	signature move. Navigation and controls are standard web controls (buttons, tabs, inputs, selects,
10	tables, badges). All data below is synthetic demo data; show a small "Demo data" label in the footer or
11	top bar.
12	
13	Shell (both screens): app name "Smart Campaign Composer"; nav items: Campaigns (active), Settings,
14	Users & roles; a "New campaign" primary action; signed-in user "Ayşe Kaya · Marketer".
15	
16	## Screen 1 — Content review (wizard step 3 of 4)
17	
18	Campaign: **"Sepet hatırlatma · %30"** (cart reminder, 30% off). Wizard steps: Brief ✓ · Plan ✓ ·
19	**Content** (current) · Approve & launch.
20	
21	Plan summary (compact, read-only here, "Edit plan" link):
22	- Segment: city = İstanbul AND last_cart_add_at within last 30 days AND cart_open = true
23	- Reach: 4,812 customers · SMS 3,940 (consented) · Email 4,
… [4207 more characters]
```
</details>

**🔧 Read**

`~/.claude/skills/impeccable/reference/craft-floor.md`
<details><summary>Result</summary>

```
1	# Craft floor
2	
3	Load this after the direction is settled, and build without announcing the checklist. A pinned brief or the committed visual world overrides anything here; your own habit does not. When the design hook is active it already enforces the mechanical checks below as you edit: act on its findings instead of re-auditing each rule.
4	
5	## Verify
6	
7	Each of these is a check on the built result, not an intention. Run them together in the batched inspection rounds, not as separate screenshot trips; the checks share one render.
8	
9	- **Contrast:** body and placeholder text ≥4.5:1, large text ≥3:1. On colored surfaces tint secondary text from that hue or the foreground; never gray.
10	- **Depth:** shadows carry an offset and a soft blur. A zero-offset colored halo is decoration.
11	- **Spacing:** tight groups, generous separation, more space above a heading than below it. Read the computed values.
12	- **Type:** body measure 65–75ch, display max 6rem, tracking floor -0.04em, balanced headings, obvious scale and weight steps. Run the real copy at every breakpoint and fix what overflows.
13	- **Motion:** one authored moment, not scattered effects and not one identical entrance on every section. Exponential ease-out from an already-visible default. Reach past transform and opacity: blur, backdrop-filter, clip-path, mask, and shadow belong to the palette when they stay smooth.
14	- **States:** hover, disabled, loading, error, empty. Plus real content, working control
… [3103 more characters]
```
</details>

**🔧 Bash** — List decision mocks directory

```
ls -la ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/
```
<details><summary>Result</summary>

```
total 40
drwxr-xr-x@ 4 hakan  staff   128 30 Kas 16:27 .
drwxr-xr-x@ 3 hakan  staff    96 30 Kas 16:27 ..
-rw-r--r--@ 1 hakan  staff  5576 30 Kas 16:27 _brief.md
-rw-r--r--@ 1 hakan  staff  8544 30 Kas 16:27 payload.json
```
</details>

**🔧 Write**

`~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick.html`
```
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>SCC · Content review · Press Proof</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Public+Sans:ital,wght@0,400;0,500;0,600;0,700;1,400&family=Red+Hat+Mono:wght@400;500;600&display=swap" rel="stylesheet">
<style>
:root{--k:#111;--c:#0093D0;--m:#D6007A;--y:#FFD400;--r:#D7261E;--q:#EEF0F2;--mute:#5B626B;--line:#DADDE1;--sans:'Public Sans',system-ui,sans-serif;--mono:'Red Hat Mono',ui-monospace,monospace}
*{box-sizing:border-box}html,body{width:1440px;height:900px;overflow:hidden;margin:0}
body{background:#fff;color:var(--k);font:400 13px/1.45 var(--sans);font-variant-numeric:tabular-nums;-webkit-font-smoothing:antialiased}
::selection{background:#BFE3F4;color:var(--k)}
:focus-visible{outline:2px solid var(--c);outline-offset:2px}
a{color:inherit}button{font:inherit;color:inherit;cursor:pointer}
.mono{font-family:var(--mono);font-variant-numeric:tabular-nums}
svg.i{width:14px;height:14px;fill:none;stroke:currentColor;stroke-width:1.5;stroke-linecap:round;stroke-linejoin:round;flex:
… [16888 more characters]
```
<details><summary>Result</summary>

```
File created successfully at: ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick.html (file state is current in your context — no need to Read it back)
```
</details>

**🔧 Bash** — Fix id, count lines, check for Chrome

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && sed -i '' 's/<p class="why">/<p class="why" id="why">/' model-pick.html && wc -l model-pick.html && ls "/Applications/Google Chrome.app/Contents/MacOS/" 2>/dev/null
```
<details><summary>Result</summary>

```
183 model-pick.html
Google Chrome
[This command modified 1 file you've previously read: .impeccable/mocks/decision/model-pick.html. Call Read before editing.]
```
</details>

**🔧 Bash** — Screenshot screen 1 with headless Chrome

```
S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad; mkdir -p $S; "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=4000 --screenshot=$S/s1.png "file://~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick.html" 2>&1 | tail -2
```
<details><summary>Result</summary>

```
[9754:109021568:1130/163248.815315:ERROR:ui/display/mac/cv_display_link_mac.mm:191] CVDisplayLinkCreateWithCGDisplay failed. CVReturn: -6670
217520 bytes written to file /private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s1.png
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s1.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Adjust grid height and segment chip font

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && sed -i '' -e 's/gap:20px 22px;height:592px/gap:20px 22px;height:624px/' -e 's/\.code{font:500 11.5px\/1.5 var(--mono)/.code{font:500 12px\/1.5 var(--sans)/' model-pick.html && grep -c "height:624px" model-pick.html
```
<details><summary>Result</summary>

```
1
[This command modified 1 file you've previously read: .impeccable/mocks/decision/model-pick.html. Call Read before editing.]
```
</details>

**🔧 Write**

`~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick-dashboard.html`
```
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>SCC · Live dashboard · Press Proof</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Public+Sans:wght@400;500;600;700&family=Red+Hat+Mono:wght@400;500;600&display=swap" rel="stylesheet">
<style>
:root{--k:#111;--c:#0093D0;--m:#D6007A;--y:#FFD400;--r:#D7261E;--q:#EEF0F2;--mute:#5B626B;--line:#DADDE1;--sans:'Public Sans',system-ui,sans-serif;--mono:'Red Hat Mono',ui-monospace,monospace}
*{box-sizing:border-box}html,body{width:1440px;height:900px;overflow:hidden;margin:0}
body{background:#fff;color:var(--k);font:400 13px/1.45 var(--sans);font-variant-numeric:tabular-nums;-webkit-font-smoothing:antialiased}
::selection{background:#BFE3F4;color:var(--k)}
:focus-visible{outline:2px solid var(--c);outline-offset:2px}
a{color:inherit}button{font:inherit;color:inherit;cursor:pointer}
.mono{font-family:var(--mono);font-variant-numeric:tabular-nums}
svg.i{width:14px;height:14px;fill:none;stroke:currentColor;stroke-width:1.5;stroke-linecap:round;stroke-linejoin:round;flex:none}
.reg{width:14
… [13863 more characters]
```

**🔧 Bash** — Count lines and screenshot both screens

```
S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad; D=~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision; wc -l $D/*.html; for f in model-pick model-pick-dashboard; do "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=4000 --screenshot=$S/$f.png "file://$D/$f.html" >/dev/null 2>&1; done; ls $S
```
<details><summary>Result</summary>

```
File created successfully at: ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick-dashboard.html (file state is current in your context — no need to Read it back)
```
</details>
<details><summary>Result</summary>

```
158 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned.html
     191 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/challenger-density.html
     166 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/challenger-grid.html
     170 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/challenger-wayfinding-dashboard.html
     159 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/challenger-wayfinding.html
     161 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick-dashboard.html
     183 ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick.html
    1188 total
challenger-wayfinding-dashboard.png
challenger-wayfinding.png
d1.png
grid
model-pick-dashboard.png
model-pick.png
s1.png
vercheck
wf1.png
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/model-pick-dashboard.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Tighten dashboard tables and re-screenshot both

```
D=~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision; S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad
cd $D && sed -i '' -e 's/td{padding:5px 8px;border-bottom:1px solid var(--q);height:26px}/td{padding:3px 8px;border-bottom:1px solid var(--q);height:24px}/' -e 's/grid-template-columns:170px 1fr 380px/grid-template-columns:170px 1fr 410px/' -e 's|<div class="lg" style="margin-top:4px">Quiet hours 21:00–09:00 recipient time · <b>0</b> held</div>|<div style="margin-top:4px;font-size:12px;color:var(--mute)">Quiet hours 21:00–09:00 recipient time · 0 held now</div>|' model-pick-dashboard.html && grep -c "0 held now" model-pick-dashboard.html
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=4000 --screenshot=$S/model-pick-dashboard.png "file://$D/model-pick-dashboard.html" >/dev/null 2>&1
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=4000 --screenshot=$S/model-pick.png "file://$D/model-pick.html" >/dev/null 2>&1
```
<details><summary>Result</summary>

```
1
[This command modified 1 file you've previously read: .impeccable/mocks/decision/model-pick-dashboard.html. Call Read before editing.]
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/model-pick-dashboard.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/model-pick.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Loosen dashboard vertical rhythm and re-screenshot

```
D=~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision; cd $D && sed -i '' -e 's/main{padding:18px 28px 0;display:grid;gap:22px}/main{padding:20px 28px 0;display:grid;gap:30px}/' -e 's/border-bottom:1px solid var(--q);height:24px}/border-bottom:1px solid var(--q);height:25px}/' model-pick-dashboard.html && grep -c "gap:30px}" model-pick-dashboard.html && S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad && "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=4000 --screenshot=$S/model-pick-dashboard.png "file://$D/model-pick-dashboard.html" >/dev/null 2>&1
```
<details><summary>Result</summary>

```
1
[This command modified 1 file you've previously read: .impeccable/mocks/decision/model-pick-dashboard.html. Call Read before editing.]
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/model-pick-dashboard.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 SubagentHandback**

```
{
 "message": "~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick.html (183 lines)\n~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/model-pick-dashboard.html (161 lines)\n\nWhat I couldn't fit: the strike-through on Email · EN · B has no drawn leader line to its margin note. The dashboard has no tab bar under the header and shows 3 of the 18 failed recipients, with a \"View all\" link. Both screens were checked in headless Chrome at 1440×900 and nothing gets cut off."
}
```
<details><summary>Result</summary>

```
{"success":true,"message":"Report delivered to your caller."}
```
</details>
