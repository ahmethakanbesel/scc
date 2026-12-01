# Subagent: Sketch Media Plan direction

- Parent session: [2026-11-30-1443-feature-lists-from-case-txt](../2026-11-30-1443-feature-lists-from-case-txt.md)


## 👤 User

You are writing two static HTML design sketches for one visual direction of a web app. Work in ~/Code/case-studies/insider-smart-campaign-composer.

First read these files fully: `.impeccable/mocks/decision/_brief.md` (product, exact screen content, synthetic data, and sketch rules — follow them strictly), and `~/.claude/skills/impeccable/reference/craft-floor.md` (quality floor and bans).

Write exactly two files:
1. `.impeccable/mocks/decision/assigned.html` — Screen 1, Content review.
2. `.impeccable/mocks/decision/assigned-dashboard.html` — Screen 2, Live dashboard.
Each: self-contained, inline CSS, no JavaScript, only Google Fonts fetched, fixed 1440×900 with overflow hidden, under 200 lines, all content from the brief.

DIRECTION: "Media Plan" — the world of advertising-agency media plans (the landscape schedule sheet agencies send brands: channel rows, time columns, coloured insertion bars, totals column, a client sign-off box in the corner). Operate mode: the screen must read first as a polished working SaaS product (standard nav, buttons, tabs, tables). The world lends ONLY type, palette, density and ONE signature move; never its layout or a costume.
- Palette: deep spruce #0E4A3F for the header band and left rail (committed shell colour, white text on it); white ground #FFFFFF; cool grey #E7ECEA for grid lines/zebra; SMS channel = coral #E4572E; Email channel = indigo #3047C9 (variants A/B as full and lighter tints of the channel colour); amber #B7791F for warnings/retrying, red #C62828 for failure/breaker. Text #14201C.
- Type: "Archivo" (Google Fonts, use weights 400/500/600/700 and the width axis if available, e.g. family=Archivo:wdth,wght@75..125,400..700) for everything; condensed width for column headers; tabular numerals (font-variant-numeric: tabular-nums) everywhere.
- Signature move: the media-plan row. Content review: each of the 8 pieces is a plan row (channel · language · variant label in a coloured insertion cell), the text in the wide column, and the character count drawn as an insertion bar against its limit (148/160 a long coral bar; 86/80 overflowing past a limit tick in red). A "Sign-off" box bottom-right (bordered like a client approval block) holds reach, schedule and the disabled Approve button with its reason. Grid head shows guide words naming the span in view ("SMS · TR · A → Email · EN · B"). The piece under review (Email · EN · B) is marked distinctly; reviewed rows show a subtle reviewed state. All numbers right-aligned tabular.
- Dashboard: the signature move becomes the flowchart: a time axis 10:00 → 10:04 across the top, one row per channel (and per variant beneath), insertion bars filling with sent volume, a hatched red segment on Email from 10:02:41 labelled "Breaker open", a quiet-hours note. Plus a compact table of counts per channel and the A/B comparison with group sizes. Pause / Cancel actions in the header. Failed recipients row with Retry selected / Export CSV.
Quality bar: aligned grid, consistent spacing, real type scale, clear hierarchy; as clean as the best SaaS in the category and more distinctive. No eyebrow labels above headings, no hero-metric template, no nested cards, no thick coloured left borders. Status words accompany colours. Theme ::selection and :focus-visible from the palette.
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

**🔧 Bash** — List mock directory and check for Chrome

```
ls -la ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/; ls "/Applications/Google Chrome.app" 2>/dev/null | head -2
```
<details><summary>Result</summary>

```
total 72
drwxr-xr-x@ 5 hakan  staff    160 30 Kas 16:31 .
drwxr-xr-x@ 3 hakan  staff     96 30 Kas 16:27 ..
-rw-r--r--@ 1 hakan  staff   5576 30 Kas 16:27 _brief.md
-rw-r--r--@ 1 hakan  staff  15457 30 Kas 16:31 challenger-wayfinding.html
-rw-r--r--@ 1 hakan  staff   8544 30 Kas 16:27 payload.json
Contents
```
</details>

**🔧 Write**

`~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned.html`
```
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>SCC · Content review</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Archivo:wdth,wght@62..125,400..700&display=swap" rel="stylesheet">
<style>
:root{--sp:#0E4A3F;--sp2:#1A6152;--on:#C4DCD5;--ink:#14201C;--mut:#55645F;--grid:#E7ECEA;--zeb:#F6F8F7;--co:#E4572E;--co2:#F4B8A5;--co3:#FCEEE9;--in:#3047C9;--in2:#B5BFEF;--in3:#EEF0FB;--am:#B7791F;--amt:#87570F;--rd:#C62828;--rd3:#FBECEC}
html,body{width:1440px;height:900px;overflow:hidden;margin:0}
body{background:#fff;color:var(--ink);font:400 13px/1.4 Archivo,sans-serif;font-variant-numeric:tabular-nums;-webkit-font-smoothing:antialiased}
::selection{background:#CDE3DC;color:var(--ink)} :focus-visible{outline:2px solid var(--in);outline-offset:2px}
*{box-sizing:border-box} h1,h2,p,ol,ul,dl,dd{margin:0;padding:0} ol,ul{list-style:none}
.cn{font-stretch:75%;text-transform:uppercase;letter-spacing:.05em;font-weight:600}
.i{width:14px;height:14px;fill:none;stroke:currentColor;stroke-width:1.7;stroke-linecap:round;stroke-linejoin:round;f
… [18322 more characters]
```
<details><summary>Result</summary>

```
File created successfully at: ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned.html (file state is current in your context — no need to Read it back)
```
</details>

**🔧 Bash** — Count lines and screenshot screen 1 headless

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && wc -l assigned.html && S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad && mkdir -p $S && "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=5000 --screenshot=$S/s1.png "file://$PWD/assigned.html" 2>/dev/null; ls -la $S
```
<details><summary>Result</summary>

```
158 assigned.html
total 984
drwx------@ 5 hakan  wheel     160 30 Kas 16:32 .
drwx------@ 5 hakan  wheel     160 30 Kas 14:43 ..
-rw-r--r--@ 1 hakan  wheel  272763 30 Kas 16:32 s1.png
drwxr-xr-x@ 2 hakan  wheel      64 30 Kas 15:40 vercheck
-rw-r--r--@ 1 hakan  wheel  229032 30 Kas 16:31 wf1.png
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s1.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Apply layout fixes and re-screenshot screen 1

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && python3 - <<'EOF'
p='assigned.html';s=open(p).read()
R=[('.brand{display:flex;align-items:center;gap:10px;font-weight:700;font-size:15px;width:188px}','.brand{display:flex;align-items:center;gap:10px;font-weight:700;font-size:15px;white-space:nowrap;margin-right:24px}'),
('.st{display:flex;align-items:center;gap:6px;font-weight:500}','.st{display:block;font-weight:500;line-height:1.25} .st svg{vertical-align:-2px;margin-right:5px}'),
('main{position:absolute;top:52px;left:208px;right:0;bottom:0;padding:18px 24px 16px}','main{position:absolute;top:52px;left:208px;right:0;bottom:0;padding:14px 24px 12px}'),
('margin-top:14px;height:30px}','margin-top:10px;height:30px}'),
('.low{display:grid;grid-template-columns:1fr 470px;gap:20px;margin-top:16px}','.low{display:grid;grid-template-columns:1fr 500px;gap:20px;margin-top:12px}'),
('.so{border:3px double var(--sp);padding:12px 16px 12px}','.so{border:3px double var(--sp);padding:10px 16px}'),
('row-gap:5px;margin-top:9px','row-gap:3px;margin-top:6px'),
('.pcs{display:flex;gap:3px;margin-top:4px}','.pcs{display:inline-flex;gap:3px;margin-left:10px;vertical-align:0}'),
('.pcs i{width:22px;height:8px','.pcs i{width:14px;height:8px'),
('margin-top:11px;padding-top:10px;border-top','margin-top:8px;padding-top:8px;border-top'),
('.plan{margin-top:12px;','.plan{margin-top:10px;'),
('.msg{margin-top:12px;font-size:14px','.msg{margin-top:10px;font-size:14px'),
]
for a,b in R:
    assert a in s,a; s=s.replace(a,b)
open(p,'w').write(s)
EOF
S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad; "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=5000 --screenshot=$S/s1.png "file://$PWD/assigned.html" 2>/dev/null
```
<details><summary>Result</summary>

```
(Bash completed with no output)
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s1.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Tidy reviewed labels in screen 1

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && sed -i '' -e 's/<small>· reviewed<\/small>/<small>Reviewed<\/small>/g' -e 's/<small>· not reviewed<\/small>/<small>Not reviewed yet<\/small>/' assigned.html && grep -c "Reviewed</small>" assigned.html && wc -l assigned.html
```
<details><summary>Result</summary>

```
4
     158 assigned.html
[This command modified 1 file you've previously read: .impeccable/mocks/decision/assigned.html. Call Read before editing.]
```
</details>

**🔧 Bash** — Generate throughput step-area paths

```
python3 -c "
import random
random.seed(4)
def area(rates,step,yb=52,k=0.48):
    d='M0 %d'%yb; x=0
    for r in rates:
        y=round(yb-r*k,1); d+=' V%s H%s'%(y,round(x+step,1)); x+=step
    return d+' V%d Z'%yb
sms=[96,99,97,100,95,98,99,96,100,97,98,95,99,97,98,99]
print(area(sms,40))
em=[89,91,90,92,88,90,91,89,90,92,88,90,91]
d=area(em,40)  # 520
print(d)
"
```
<details><summary>Result</summary>

```
M0 52 V5.9 H40 V4.5 H80 V5.4 H120 V4.0 H160 V6.4 H200 V5.0 H240 V4.5 H280 V5.9 H320 V4.0 H360 V5.4 H400 V5.0 H440 V6.4 H480 V4.5 H520 V5.4 H560 V5.0 H600 V4.5 H640 V52 Z
M0 52 V9.3 H40 V8.3 H80 V8.8 H120 V7.8 H160 V9.8 H200 V8.8 H240 V8.3 H280 V9.3 H320 V8.8 H360 V7.8 H400 V9.8 H440 V8.8 H480 V8.3 H520 V52 Z
```
</details>

**🔧 Write**

`~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned-dashboard.html`
```
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>SCC · Live dashboard</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Archivo:wdth,wght@62..125,400..700&display=swap" rel="stylesheet">
<style>
:root{--sp:#0E4A3F;--sp2:#1A6152;--on:#C4DCD5;--ink:#14201C;--mut:#55645F;--grid:#E7ECEA;--zeb:#F6F8F7;--co:#E4572E;--co2:#F4B8A5;--in:#3047C9;--in2:#B5BFEF;--am:#B7791F;--amt:#87570F;--rd:#C62828;--rd3:#FBECEC}
html,body{width:1440px;height:900px;overflow:hidden;margin:0}
body{background:#fff;color:var(--ink);font:400 13px/1.4 Archivo,sans-serif;font-variant-numeric:tabular-nums;-webkit-font-smoothing:antialiased}
::selection{background:#CDE3DC;color:var(--ink)} :focus-visible{outline:2px solid var(--in);outline-offset:2px}
*{box-sizing:border-box} h1,h2,p,ul,dl,dd{margin:0;padding:0} ul{list-style:none}
.cn{font-stretch:75%;text-transform:uppercase;letter-spacing:.05em;font-weight:700;font-size:12px}
.i{width:14px;height:14px;fill:none;stroke:currentColor;stroke-width:1.7;stroke-linecap:round;stroke-linejoin:round;flex:none}
button{fo
… [15241 more characters]
```
<details><summary>Result</summary>

```
File created successfully at: ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned-dashboard.html (file state is current in your context — no need to Read it back)
```
</details>

**🔧 Bash** — Screenshot screen 2 headless

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && wc -l assigned-dashboard.html && S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad; "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=5000 --screenshot=$S/s2.png "file://$PWD/assigned-dashboard.html" 2>/dev/null
```
<details><summary>Result</summary>

```
131 assigned-dashboard.html
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s2.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Rescale flowchart, compact channel table, re-screenshot

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && python3 - <<'EOF'
p='assigned-dashboard.html';s=open(p).read()
R=[('grid-template-columns:200px 800px 1fr','grid-template-columns:200px 760px 1fr'),
('transparent 1px 200px','transparent 1px 190px'),
('<span style="left:200px">10:01</span><span style="left:400px">10:02</span><span style="left:600px">10:03</span><span style="left:800px">10:04</span>','<span style="left:190px">10:01</span><span style="left:380px">10:02</span><span style="left:570px">10:03</span><span style="left:760px">10:04</span>'),
('.now{position:absolute;left:840px','.now{position:absolute;left:808px'),
('.brk{position:absolute;left:537px','.brk{position:absolute;left:511px'),
('left:692px;top:30px','left:658px;top:30px'),('left:650px;top:30px','left:618px;top:30px'),
('width:640px;','width:608px;'),('width:536.7px;','width:509.9px;'),('left:536.7px;width:103.3px','left:509.9px;width:98.1px'),
('.ch{height:64px} .vr{height:30px}','.ch{height:68px} .vr{height:32px}'),
('.vb{position:absolute;left:0;top:10px;height:10px}','.vb{position:absolute;left:0;top:11px;height:10px}'),
('.low{display:grid;grid-template-columns:1fr 410px;gap:28px;margin-top:24px}','.low{display:grid;grid-template-columns:1fr 390px;gap:36px;margin-top:28px}'),
('<th>Rate</th><th>Status</th>','<th>Rate</th>'),
('<td><b>SMS</b><small>consented</small></td>','<td><b>SMS</b><small><span class="st ok"><i class="dot"></i>Sending</span></small></td>'),
('<td><span class="st ok"><i class="dot"></i>Sending</span></td></tr>','</tr>'),
('<td><b>Email</b><small>&nbsp;</small></td>','<td><b>Email</b><small><span class="st rd"><svg class="i" style="width:12px;height:12px" viewBox="0 0 16 16"><path d="M8 2 14.5 13.5h-13z"/><path d="M8 6.5v3"/></svg>Breaker open</span></small></td>'),
('<td><span class="st rd"><svg class="i" viewBox="0 0 16 16"><path d="M8 2 14.5 13.5h-13z"/><path d="M8 6.5v3"/></svg>Breaker open</span></td></tr>','</tr>'),
('<small>waiting on breaker</small>','<small>on breaker</small>'),
('<td>98</td><td></td></tr>','<td>98</td></tr>'),
('<span><i style="background:var(--ink);opacity:.25"></i>A full · B light tint</span>','<span><i style="background:var(--co);margin-right:2px"></i><i style="background:var(--co2)"></i>Variant A · B</span>'),
]
for a,b in R:
    n=s.count(a); assert n>=1,a; s=s.replace(a,b)
s=s.replace('<svg width="800" height="64" viewBox="0 -6 800 64"','<svg width="760" height="68" viewBox="0 -6 800 64" preserveAspectRatio="none"')
open(p,'w').write(s)
EOF
S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad; "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=5000 --screenshot=$S/s2.png "file://$PWD/assigned-dashboard.html" 2>/dev/null; wc -l assigned-dashboard.html
```
<details><summary>Result</summary>

```
131 assigned-dashboard.html
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s2.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 Bash** — Fix lower grid widths and re-screenshot

```
cd ~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision && sed -i '' -e 's/grid-template-columns:1fr 390px;gap:36px;margin-top:28px/grid-template-columns:minmax(0,1fr) 350px;gap:28px;margin-top:28px/' -e 's/.pb i{position:absolute;right:0;top:0;bottom:0}/.pb i{position:absolute;left:0;top:0;bottom:0}/' assigned-dashboard.html && S=/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad; "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 --virtual-time-budget=5000 --screenshot=$S/s2.png "file://$PWD/assigned-dashboard.html" 2>/dev/null
```
<details><summary>Result</summary>

```
[This command modified 1 file you've previously read: .impeccable/mocks/decision/assigned-dashboard.html. Call Read before editing.]
```
</details>

**🔧 Read**

`/private/tmp/claude-501/-~-Code-case-studies-insider-smart-campaign-composer/21543dda-1478-4754-99a8-d44c226cfe18/scratchpad/s2.png`
<details><summary>Result</summary>

```
[image]
```
</details>

**🔧 SubagentHandback**

```
{
 "message": "~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned.html\n~/Code/case-studies/insider-smart-campaign-composer/.impeccable/mocks/decision/assigned-dashboard.html\nEverything in the brief fits on both screens. Two things are mine rather than the brief's: the preview's filled link \"scc.link/s/7Hq2\", and the totals row on the dashboard (my sums of the brief's numbers). Coral is too light for small text to pass contrast, so it is used only as fills and for the large A/B letters."
}
```
<details><summary>Result</summary>

```
{"success":true,"message":"Report delivered to your caller."}
```
</details>
