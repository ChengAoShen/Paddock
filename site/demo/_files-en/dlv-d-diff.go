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
