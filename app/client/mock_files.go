package client

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"
)

var mockFiles sync.Map // id → []byte

// mockFile returns the bytes of a sample deliverable or attachment.
func mockFile(id string) []byte {
	if b, ok := mockFiles.Load(id); ok {
		return b.([]byte)
	}
	var b []byte
	switch id {
	case "d-shot":
		b = signinPNG(false)
	case "mock-design", "d-toolshot":
		b = signinPNG(true)
	case "d-pricing":
		b = pricingPNG()
	case "d-threat":
		b = threatPDF()
	case "d-notes":
		b = []byte(designNotes)
	case "d-diff":
		b = []byte(strings.TrimLeft(sampleDiff, "\n"))
	case "d-code":
		b = []byte(sampleCode)
	case "d-proto":
		b = []byte(prototypeHTML)
	case "d-timings":
		b = []byte("step,p50_ms,p95_ms\nbegin,38,71\nfinish,52,118\nverify,9,21\n")
	case "d-rollout":
		b = []byte("# Rollout checklist\n\n- [x] Flag `passkey_signin` off by default\n- [ ] Staging soak, one day\n- [ ] Turn on for 5% of sign-ins\n")
	case "d-scratch":
		b = []byte("navigator.credentials.get needs a user gesture on Safari.\nRP ID must match the cookie domain.\n")
	default:
		return nil
	}
	mockFiles.Store(id, b)
	return b
}

func mockMime(id string) string {
	switch id {
	case "d-shot", "mock-design", "d-pricing", "d-toolshot":
		return "image/png"
	case "d-threat":
		return "application/pdf"
	case "d-notes", "d-rollout":
		return "text/markdown; charset=utf-8"
	case "d-timings":
		return "text/csv; charset=utf-8"
	case "d-scratch":
		return "text/plain; charset=utf-8"
	case "d-diff":
		return "text/x-diff; charset=utf-8"
	case "d-code":
		return "text/plain; charset=utf-8"
	case "d-proto":
		return "text/html; charset=utf-8"
	}
	return "application/octet-stream"
}

// canvas is a tiny drawing helper for the sample screenshots.
type canvas struct{ img *image.RGBA }

func newCanvas(w, h int, bg color.RGBA) *canvas {
	c := &canvas{image.NewRGBA(image.Rect(0, 0, w, h))}
	draw.Draw(c.img, c.img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	return c
}

// rect fills a rounded rectangle.
func (c *canvas) rect(x, y, w, h, r int, col color.RGBA) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			dx, dy := 0, 0
			switch {
			case xx < x+r:
				dx = x + r - xx
			case xx >= x+w-r:
				dx = xx - (x + w - r - 1)
			}
			switch {
			case yy < y+r:
				dy = y + r - yy
			case yy >= y+h-r:
				dy = yy - (y + h - r - 1)
			}
			if dx*dx+dy*dy > r*r {
				continue
			}
			c.img.SetRGBA(xx, yy, col)
		}
	}
}

func (c *canvas) png() []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, c.img)
	return buf.Bytes()
}

var (
	white  = color.RGBA{255, 255, 255, 255}
	paper  = color.RGBA{245, 245, 247, 255}
	line   = color.RGBA{220, 220, 225, 255}
	ink    = color.RGBA{60, 60, 67, 255}
	soft   = color.RGBA{174, 174, 178, 255}
	navy   = color.RGBA{29, 43, 58, 255}
	gold   = color.RGBA{168, 141, 94, 255}
	darkbg = color.RGBA{28, 28, 30, 255}
	darkcd = color.RGBA{44, 44, 46, 255}
)

// signinPNG draws the sign-in page with a passkey button; sketch draws it
// as the hand-off design instead.
func signinPNG(sketch bool) []byte {
	c := newCanvas(1200, 760, paper)
	c.rect(0, 0, 1200, 56, 0, white)
	c.rect(32, 20, 110, 16, 4, navy)
	for i := range 3 {
		c.rect(900+i*92, 22, 70, 12, 4, soft)
	}
	c.rect(400, 140, 400, 470, 18, white)
	c.rect(401, 141, 398, 1, 0, line)
	c.rect(440, 180, 180, 22, 6, ink)
	c.rect(440, 216, 260, 12, 4, soft)
	c.rect(440, 264, 320, 52, 12, navy) // passkey button
	c.rect(560, 284, 80, 12, 4, white)
	c.rect(440, 344, 320, 1, 0, line)
	c.rect(440, 372, 70, 10, 3, soft)
	c.rect(440, 390, 320, 42, 10, paper)
	c.rect(440, 448, 70, 10, 3, soft)
	c.rect(440, 466, 320, 42, 10, paper)
	c.rect(440, 532, 320, 44, 12, line)
	if sketch {
		c.rect(780, 254, 10, 72, 3, gold)
	}
	return c.png()
}

func pricingPNG() []byte {
	c := newCanvas(1200, 760, darkbg)
	c.rect(0, 0, 1200, 56, 0, darkcd)
	c.rect(480, 100, 240, 26, 6, white)
	c.rect(430, 140, 340, 12, 4, soft)
	for i := range 3 {
		x := 150 + i*310
		bg := darkcd
		if i == 1 {
			bg = color.RGBA{58, 58, 60, 255}
		}
		c.rect(x, 200, 280, 440, 18, bg)
		c.rect(x+28, 236, 90, 16, 5, white)
		c.rect(x+28, 276, 140, 34, 6, white)
		for j := range 5 {
			c.rect(x+28, 344+j*34, 200-j*14, 10, 4, soft)
		}
		btn := color.RGBA{99, 99, 102, 255}
		if i == 1 {
			btn = color.RGBA{247, 242, 232, 255}
		}
		c.rect(x+28, 572, 224, 44, 12, btn)
	}
	return c.png()
}

// threatPDF writes a one-page PDF report with a heading and paragraphs.
func threatPDF() []byte {
	lines := []struct {
		size float64
		text string
	}{
		{20, "Passkey sign-in: threat model"},
		{10, "Security review by OpenCode (glm-5.3) on build-server for task \"Passkey sign-in\""},
		{13, "1. Replay"},
		{11, "Challenges are single use and bound to the session cookie. FinishLogin must reject a"},
		{11, "challenge it has seen, and one older than 5 minutes (Backend is adding the check)."},
		{13, "2. Origin and RP ID"},
		{11, "The relying party ID is paddock.ing; the verifier checks clientDataJSON.origin against"},
		{11, "an allow list, so a look-alike domain cannot obtain a valid assertion."},
		{13, "3. Account recovery"},
		{11, "Passwords stay available. Removing the last passkey requires a fresh password sign-in."},
		{13, "4. Credential storage"},
		{11, "Only public keys and sign counts are stored. A counter going backwards is logged as a"},
		{11, "possible cloned authenticator and the credential is disabled."},
		{13, "Verdict"},
		{11, "Ship once the expiry check lands and the tests in internal/auth pass."},
	}
	var content strings.Builder
	y := 790.0
	for i, l := range lines {
		if i > 0 && l.size >= 13 {
			y -= 10
		}
		font := "F1"
		if l.size >= 13 {
			font = "F2"
		}
		text := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(l.text)
		fmt.Fprintf(&content, "BT /%s %.0f Tf 56 %.0f Td (%s) Tj ET\n", font, l.size, y, text)
		y -= l.size * 1.7
	}
	stream := content.String()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

const designNotes = `# Passkey sign-in: design notes (v3)

**Owner:** Lead (Claude Code) · **Branch:** ` + "`paddock/passkey-signin`" + `

## Goal

Let people sign in with a passkey from the sign-in page, without an email
field first (discoverable credentials), and keep the password form as it is.

## Flow

1. The page asks ` + "`POST /auth/passkey/begin`" + ` for a challenge.
2. The browser shows the system passkey sheet (` + "`navigator.credentials.get`" + `).
3. The page posts the assertion to ` + "`POST /auth/passkey/finish`" + `.
4. The server verifies it, creates the session cookie and redirects.

| Step | Owner | Status |
|---|---|---|
| Handlers and credential store | Backend (Codex) | review |
| Sign-in button and fallback | Frontend (Antigravity) | done |
| Threat model | Security review (OpenCode) | done |
| Expiry check in FinishLogin | Backend (Codex) | waiting for approval |

## Open questions

- Should we offer to create a passkey right after a password sign-in?
  *Proposal:* yes, once, with "Not now" remembered for 30 days.
- Conditional UI (autofill) is a follow-up; it needs the email field.

> Browsers without WebAuthn get the password form only; nothing changes for them.
`

const sampleDiff = `
--- a/internal/auth/passkey.go
+++ b/internal/auth/passkey.go
@@ -38,9 +38,15 @@ func (p *Passkeys) BeginLogin(ctx context.Context) (*Challenge, error) {
 // FinishLogin verifies the assertion and returns the user it signs in.
 func (p *Passkeys) FinishLogin(ctx context.Context, id string, resp []byte) (*User, error) {
+	ch, ok := p.challenges.Take(id)
+	if !ok {
+		return nil, ErrUnknownChallenge
+	}
+	if time.Now().After(ch.Expires) {
+		return nil, ErrChallengeExpired
+	}
 	cred, err := p.rp.Verify(ctx, id, resp)
 	if err != nil {
 		return nil, ErrBadAssertion
 	}
-	return p.userFor(ctx, cred)
+	return p.userFor(ctx, cred.WithCounter(ch.Counter))
 }
`

const sampleCode = `package pool

import (
	"context"
	"sync"
	"time"
)

// Poller asks a provider for its quota windows, one poll at a time.
type Poller struct {
	mu   sync.Mutex // serializes polls: two at once raced on plan
	last time.Time
	poll func(context.Context) (Plan, error)
}

// Poll refreshes the plan unless one was read in the last minute.
func (p *Poller) Poll(ctx context.Context) (Plan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.last) < time.Minute {
		return p.cached, nil
	}
	plan, err := p.poll(ctx)
	if err != nil {
		return Plan{}, err
	}
	p.last, p.cached = time.Now(), plan
	return plan, nil
}
`

const prototypeHTML = `<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Sign in</title>
<style>
:root{color-scheme:light dark;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f5f5f7;color:#1d1d1f}
@media (prefers-color-scheme:dark){body{background:#1c1c1e;color:#f5f5f7}.card{background:#2c2c2e!important;border-color:#3a3a3c!important}input{background:#1c1c1e!important;color:inherit}}
.card{width:340px;background:#fff;border:1px solid #e5e5ea;border-radius:16px;padding:28px}
h1{font-size:22px;margin:0 0 4px}p{margin:0 0 20px;color:#86868b;font-size:14px}
button{width:100%;height:44px;border-radius:10px;border:0;font-size:15px;font-weight:600;cursor:pointer}
.pk{background:#1d2b3a;color:#fff}.pw{background:transparent;border:1px solid #d2d2d7;color:inherit;margin-top:10px}
label{display:block;font-size:12px;color:#86868b;margin:14px 0 6px}input{width:100%;box-sizing:border-box;height:38px;border-radius:8px;border:1px solid #d2d2d7;padding:0 10px;font-size:14px}
.or{display:flex;align-items:center;gap:8px;color:#86868b;font-size:12px;margin:18px 0 4px}.or:before,.or:after{content:"";flex:1;height:1px;background:#d2d2d7}
#msg{font-size:13px;margin-top:12px;min-height:18px}
</style></head><body>
<div class="card"><h1>Sign in</h1><p>Welcome back to Paddock.</p>
<button class="pk" id="pk">Sign in with a passkey</button>
<div class="or">or use your password</div>
<label>Email</label><input type="email" placeholder="you@example.com">
<label>Password</label><input type="password">
<button class="pw">Sign in</button><div id="msg"></div></div>
<script>
document.getElementById('pk').onclick=function(){var m=document.getElementById('msg');m.textContent='Waiting for your passkey…';setTimeout(function(){m.textContent='Signed in (prototype)';},900)};
</script></body></html>
`

var _ FileFinder = (*Mock)(nil)
var _ FileFinder = (*Live)(nil)

// mockWorktree are the files of every sample session's worktree.
var mockWorktree = []string{
	"README.md",
	"go.mod",
	"internal/auth/challenge.go",
	"internal/auth/login.go",
	"internal/auth/login_test.go",
	"internal/server/routes.go",
	"web/src/login.tsx",
}

// SessionFiles lists the sample worktree's files containing q.
func (m *Mock) SessionFiles(ctx context.Context, id, q string) ([]string, error) {
	if _, err := m.Session(ctx, id); err != nil {
		return nil, err
	}
	q = strings.ToLower(q)
	var out []string
	for _, f := range mockWorktree {
		if strings.Contains(strings.ToLower(f), q) {
			out = append(out, f)
		}
	}
	return out, nil
}
