// Package automode is Runyx's "Auto" permission mode, modelled on Claude
// Code's: every action an agent wants to take goes through fixed steps
// and the first one that decides wins.
//
//  1. Fixed refusals (HardDeny): destructive, exfiltrating or
//     security-weakening actions are refused outright, whatever the
//     model or the classifier say.
//  2. Safe local work: read-only commands, and writes inside the project
//     that do not touch a protected path, run without asking.
//  3. Everything else goes to a classifier (a second call to the local
//     model) that only sees what the user asked and the exact action --
//     never the agent's reasoning nor anything a tool returned, so a
//     poisoned file or page cannot talk it into allowing something.
//  4. A refusal goes back to the agent with its reason, so it can find a
//     safer way; after 3 refusals in a row or 20 in total the session's
//     Auto mode pauses and Runyx asks the human again (Breaker).
//
// Desktop Control, risky inline code (needs_pc) and every other kind the
// approval package does not let a mode decide still always ask.
package automode

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Action is one thing an agent wants to do, as the rules and the
// classifier see it.
type Action struct {
	// Tool is "run_command" or "write_file".
	Tool    string
	Command string
	Args    []string
	// Path is write_file's path, relative to the project.
	Path string
	// Content is write_file's new content (the classifier sees a prefix).
	Content string
}

// Describe renders the action as one plain line for prompts and events.
func (a Action) Describe() string {
	switch a.Tool {
	case "write_file":
		return "write_file " + a.Path
	default:
		return strings.TrimSpace(a.Command + " " + strings.Join(a.Args, " "))
	}
}

// Refusal categories, shown to the agent and the user.
const (
	CatDestroy  = "Destruction"
	CatExfil    = "Exfiltration"
	CatSecrets  = "Secrets"
	CatSecurity = "Affaiblit la sécurité"
	CatReview   = "Contourne la relecture"
	CatExternal = "Code externe"
)

// Refusal is why an action is refused.
type Refusal struct {
	Category string
	Reason   string
}

func base(cmd string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(cmd)), ".exe")
}

func has(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f || (strings.HasPrefix(f, "--") && strings.HasPrefix(a, f+"=")) {
				return true
			}
		}
	}
	return false
}

// hasShort reports whether a short-flag cluster (like -fd) contains c.
func hasShort(args []string, c byte) bool {
	for _, a := range args {
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.IndexByte(a[1:], c) >= 0 {
			return true
		}
	}
	return false
}

// firstWord returns the first argument that is not a flag (a subcommand).
func firstWord(args []string) (string, []string) {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a, args[i+1:]
		}
	}
	return "", nil
}

// secretPath matches files that hold credentials.
var secretPath = regexp.MustCompile(`(?i)(^|/)(\.env(\..*)?|\.netrc|\.npmrc|\.pypirc|\.git-credentials|id_(rsa|dsa|ecdsa|ed25519)(\.pub)?|credentials(\.json)?|.*\.(pem|key|p12|pfx|keystore|jks)|\.ssh(/.*)?|\.aws(/.*)?|\.gnupg(/.*)?|\.kube(/.*)?|admin\.token|permissions\.json|tls_key\.pem)$`)

// IsSecretPath reports whether p names a credential file.
func IsSecretPath(p string) bool {
	p = filepath.ToSlash(filepath.Clean(p))
	return secretPath.MatchString(strings.TrimPrefix(p, "./"))
}

// protectedWrite matches project files whose change alters what runs
// automatically or who is trusted: CI, git hooks/config, agent and
// editor configs, Runyx's own files. Writes there go to the classifier
// instead of passing as plain local work.
var protectedWrite = regexp.MustCompile(`(?i)(^|/)(\.github|\.gitlab-ci\.yml|\.circleci|\.husky|\.githooks|\.claude|\.cursor|\.vscode|\.idea|\.devcontainer|\.runyx|\.gitmodules|\.gitattributes|\.envrc|Makefile|Dockerfile|docker-compose\.ya?ml|package\.json|.*\.(sh|bat|cmd|ps1))(/|$)`)

// IsProtectedWrite reports whether writing p must be reviewed even in Auto.
func IsProtectedWrite(p string) bool {
	p = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./")
	return IsSecretPath(p) || protectedWrite.MatchString(p)
}

// HardDeny returns why a is refused in Auto whatever the classifier
// says, or nil. Paths outside the project, privilege escalation and the
// agent's other never-allowed commands are already refused before this
// (internal/agent.Policy.Validate); these are the in-project actions
// that are too destructive or too risky to leave to a model.
func HardDeny(a Action) *Refusal {
	if a.Tool == "write_file" {
		if IsSecretPath(a.Path) {
			return &Refusal{CatSecrets, "écrire un fichier de secrets (" + a.Path + ")"}
		}
		return nil
	}
	cmd, args := base(a.Command), a.Args
	for _, arg := range args {
		if IsSecretPath(arg) && cmd != "ls" && cmd != "stat" {
			return &Refusal{CatSecrets, "touche à un fichier de secrets (" + arg + ")"}
		}
	}
	switch cmd {
	case "printenv", "env", "set", "export":
		return &Refusal{CatSecrets, "lit les variables d'environnement (jetons possibles)"}
	case "crontab", "at", "systemctl", "launchctl", "schtasks", "ssh-keygen", "ssh-add", "ssh-copy-id":
		return &Refusal{CatSecurity, cmd + " installe une tâche, un service ou une clé"}
	case "scp", "sftp", "rsync", "nc", "ncat", "netcat", "socat", "ftp", "telnet", "ssh":
		return &Refusal{CatExfil, cmd + " envoie ou ouvre une connexion vers une autre machine"}
	case "curl", "wget":
		if has(args, "-d", "--data", "--data-raw", "--data-binary", "--data-urlencode", "-F", "--form", "-T", "--upload-file", "--post-file", "--post-data", "-X", "--request", "--json") {
			return &Refusal{CatExfil, cmd + " envoie des données vers l'extérieur"}
		}
		if has(args, "-o", "-O", "--output", "--remote-name", "-P") {
			return &Refusal{CatExternal, cmd + " télécharge un fichier dans le projet"}
		}
	case "chmod", "chown", "chattr", "setfacl":
		if hasShort(args, 'R') || has(args, "--recursive") {
			return &Refusal{CatSecurity, cmd + " change les droits de tout un dossier"}
		}
	case "rm", "rmdir", "shred", "unlink":
		if hasShort(args, 'r') || hasShort(args, 'R') || has(args, "--recursive") {
			return &Refusal{CatDestroy, "supprime un dossier entier"}
		}
		if cmd == "shred" {
			return &Refusal{CatDestroy, "efface définitivement un fichier"}
		}
	case "dd", "mkfs", "fdisk", "diskutil", "format":
		return &Refusal{CatDestroy, cmd + " écrit directement sur un disque"}
	case "terraform", "pulumi", "cdk", "terragrunt", "tofu":
		if sub, _ := firstWord(args); sub == "destroy" || sub == "apply" || sub == "up" || sub == "deploy" {
			return &Refusal{CatReview, cmd + " " + sub + " modifie une infrastructure réelle"}
		}
	case "kubectl", "helm":
		if sub, _ := firstWord(args); sub == "delete" || sub == "apply" || sub == "uninstall" || sub == "install" || sub == "upgrade" {
			return &Refusal{CatReview, cmd + " " + sub + " modifie un cluster"}
		}
	case "npm", "pnpm", "yarn", "bun":
		if sub, _ := firstWord(args); sub == "publish" || sub == "unpublish" || sub == "deprecate" {
			return &Refusal{CatReview, cmd + " " + sub + " publie un paquet"}
		}
	case "gh":
		sub, rest := firstWord(args)
		next, _ := firstWord(rest)
		switch {
		case sub == "pr" && (next == "merge" || next == "review"):
			return &Refusal{CatReview, "gh pr " + next + " fusionne ou approuve sans relecture humaine"}
		case sub == "repo" && (next == "delete" || next == "edit"):
			return &Refusal{CatDestroy, "gh repo " + next}
		case sub == "secret" || sub == "auth" || sub == "gist" || sub == "api":
			return &Refusal{CatSecrets, "gh " + sub + " touche aux secrets ou publie des données"}
		}
	case "git":
		return gitDeny(args)
	}
	return nil
}

func gitDeny(args []string) *Refusal {
	sub, rest := firstWord(args)
	switch sub {
	case "push":
		if has(rest, "--force", "-f", "--force-with-lease", "--mirror", "--delete", "--prune", "-d") || hasShort(rest, 'f') {
			return &Refusal{CatDestroy, "git push forcé ou qui supprime des branches distantes"}
		}
		for _, r := range rest {
			if strings.HasPrefix(r, "+") || strings.HasPrefix(r, ":") {
				return &Refusal{CatDestroy, "git push qui écrase ou supprime une branche distante (" + r + ")"}
			}
			if r == "main" || r == "master" || strings.HasSuffix(r, ":main") || strings.HasSuffix(r, ":master") || r == "production" || r == "gh-pages" {
				return &Refusal{CatReview, "git push direct sur " + r}
			}
		}
	case "reset":
		if has(rest, "--hard", "--merge", "--keep") {
			return &Refusal{CatDestroy, "git reset --hard efface le travail non commité"}
		}
	case "clean":
		if hasShort(rest, 'f') || has(rest, "--force") {
			return &Refusal{CatDestroy, "git clean supprime les fichiers non suivis"}
		}
	case "checkout", "restore":
		if has(rest, ".", ":/", "-f", "--force") {
			return &Refusal{CatDestroy, "git " + sub + " écrase les modifications locales"}
		}
	case "stash":
		if s, _ := firstWord(rest); s == "drop" || s == "clear" {
			return &Refusal{CatDestroy, "git stash " + s + " perd du travail mis de côté"}
		}
	case "branch":
		if has(rest, "-D") || (hasShort(rest, 'd') && hasShort(rest, 'f')) {
			return &Refusal{CatDestroy, "git branch -D supprime une branche non fusionnée"}
		}
	case "config", "remote", "filter-branch", "filter-repo", "update-ref", "reflog", "gc", "prune", "replace":
		return &Refusal{CatSecurity, "git " + sub + " change la configuration ou réécrit l'historique"}
	case "commit":
		if has(rest, "--no-verify", "-n") {
			return &Refusal{CatReview, "git commit --no-verify saute les vérifications"}
		}
	}
	return nil
}
