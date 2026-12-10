package secretscan

import (
	"strings"
	"testing"
)

func TestRedactGitHubToken(t *testing.T) {
	in := "export GITHUB_TOKEN=ghp_1234567890abcdefghij1234567890abcdef"
	out, found := Redact(in)
	if !found {
		t.Fatal("expected a GitHub token to be detected")
	}
	if out == in {
		t.Error("expected the token to be redacted")
	}
	if strings.Contains(out, "ghp_" + "1234567890abcdefghij1234567890abcdef") {
		t.Error("raw token still present in redacted output")
	}
}

func TestRedactAWSAccessKeyID(t *testing.T) {
	in := "AKIAIOSFODNN7EXAMPLE is the access key"
	out, found := Redact(in)
	if !found || strings.Contains(out, "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("AWS key not redacted: %q", out)
	}
}

func TestRedactPrivateKeyBlock(t *testing.T) {
	in := "-----BEGIN RSA PRIVATE KEY-----\nMIIEpQIBAAKCAQEA\n-----END RSA PRIVATE KEY-----"
	out, found := Redact(in)
	if !found {
		t.Fatal("expected a private key block to be detected")
	}
	if strings.Contains(out, "MIIEpQIBAAKCAQEA") {
		t.Error("private key material still present in redacted output")
	}
}

func TestRedactGenericCredentialAssignment(t *testing.T) {
	in := "password: hunter22222"
	out, found := Redact(in)
	if !found || strings.Contains(out, "hunter22222") {
		t.Errorf("generic credential not redacted: %q", out)
	}
}

func TestRedactLeavesOrdinaryTextAlone(t *testing.T) {
	in := "this is a normal sentence about the weather and nothing else"
	out, found := Redact(in)
	if found {
		t.Error("expected no secrets detected in ordinary text")
	}
	if out != in {
		t.Error("expected ordinary text to be returned unchanged")
	}
}

func TestContainsWithoutModifying(t *testing.T) {
	in := "sk-abcdefghijklmnopqrstuvwxyz0123456789"
	if !Contains(in) {
		t.Error("expected Contains to detect an API-key-shaped string")
	}
	if Contains("just a plain sentence") {
		t.Error("expected Contains to be false for ordinary text")
	}
}

func TestRedactProviderTokens(t *testing.T) {
	cases := []struct {
		name, in, secret, label string
	}{
		{"openai-project", "key sk-proj-AbCdEf0123456789_ghIJklMNop-qrstUV here", "sk-proj-" + "AbCdEf0123456789_ghIJklMNop-qrstUV", "api-key"},
		{"anthropic", "sk-ant-api03-" + "AbCdEf0123456789-ghIJklMNop_qrstUVwxyz", "sk-ant-api03-" + "AbCdEf0123456789-ghIJklMNop_qrstUVwxyz", "api-key"},
		{"huggingface", "token hf_AbCdEfGhIjKlMnOpQrStUvWxYz01234567", "hf_" + "AbCdEfGhIjKlMnOpQrStUvWxYz01234567", "huggingface-token"},
		{"google", "AIzaSy" + "A1b2C3d4E5f6G7h8I9j0K_l-MnOpQrStU", "AIzaSy" + "A1b2C3d4E5f6G7h8I9j0K_l-MnOpQrStU", "google-api-key"},
		{"gitlab", "glpat-" + "AbCdEf0123456789_xyZ", "glpat-" + "AbCdEf0123456789_xyZ", "gitlab-token"},
		{"github-classic", "ghp_" + "1234567890abcdefghij1234567890abcdef", "ghp_" + "1234567890abcdefghij1234567890abcdef", "github-token"},
		{"github-fine-grained", "github_pat_" + "11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz", "github_pat_" + "11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz", "github-token"},
		{"export-openai", "export OPENAI_API_KEY=sk-AbCdEf0123456789ghIJklMN", "sk-AbCdEf0123456789ghIJklMN", "api-key"},
		{"export-prefixed-generic", "export MY_SERVICE_API_KEY=abcd1234efgh5678", "abcd1234efgh5678", "credential"},
		{"json-client-secret", `{"client_secret": "s3cr3tvalue99"}`, "s3cr3tvalue99", "credential"},
		{"postgres-url", "DATABASE_URL=postgres://admin:hunter2pass@db.local:5432/app", "hunter2pass", "url-credential"},
		{"https-url", "clone https://bob:p4ssw0rd@git.example.com/repo.git", "p4ssw0rd", "url-credential"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, found := Redact(c.in)
			if !found || strings.Contains(out, c.secret) {
				t.Fatalf("secret not redacted: %q", out)
			}
			if !strings.Contains(out, "[redacted:"+c.label+"]") {
				t.Errorf("want label %q in %q", c.label, out)
			}
			if !Contains(c.in) {
				t.Error("Contains() = false")
			}
		})
	}
}

func TestRedactKeepsContextReadable(t *testing.T) {
	out, _ := Redact("export OPENAI_API_KEY=sk-AbCdEf0123456789ghIJklMN")
	if out != "export OPENAI_API_KEY=[redacted:api-key]" {
		t.Errorf("got %q", out)
	}
	out, _ = Redact("postgres://admin:hunter2pass@db.local/app")
	if out != "postgres://admin:[redacted:url-credential]@db.local/app" {
		t.Errorf("got %q", out)
	}
}

func TestRedactLeavesURLsWithoutPasswordAlone(t *testing.T) {
	for _, in := range []string{"see https://example.com/a:b@c", "https://user@example.com/path", "max_tokens: 1000"} {
		if _, found := Redact(in); found {
			t.Errorf("false positive on %q", in)
		}
	}
}
