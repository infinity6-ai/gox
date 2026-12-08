package httpexecz

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/infinity6-ai/gox/commonz/datez"
)

func sanitizePrefix(s string, maxLen int) string {
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('_')
		}
	}
	res := strings.Trim(sb.String(), "_")
	if res == "" {
		return "none"
	}
	if len(res) > maxLen {
		res = res[:maxLen]
	}
	return strings.TrimRight(res, "_-")
}

func generateDumpBaseName(req *http.Request) string {
	ts := datez.TimeFormatTZ(time.Now())

	host := "nohost"
	if req.URL != nil && req.URL.Hostname() != "" {
		host = sanitizePrefix(req.URL.Hostname(), 24)
	}

	path := "root"
	if req.URL != nil && req.URL.Path != "" {
		p := strings.TrimPrefix(req.URL.Path, "/")
		if p != "" {
			path = sanitizePrefix(p, 24)
		}
	}

	b := make([]byte, 2)
	_, _ = rand.Read(b)
	rnd := hex.EncodeToString(b)

	return fmt.Sprintf("dump-%s-%s-%s-%s", ts, host, path, rnd)
}

func isSafeBashArg(arg string) bool {
	if arg == "" {
		return false
	}
	for _, r := range arg {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' || r == '@') {
			return false
		}
	}
	return true
}

func quoteBashArg(arg string) string {
	if arg == "" {
		return "''"
	}
	if isSafeBashArg(arg) {
		return arg
	}
	// POSIX single-quote wrapping with safe escaping for internal single quotes
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func generateScriptContent(
	command string,
	args []string,
	hasBody bool,
	hasTrace bool,
	baseName string,
) string {
	var sb strings.Builder
	sb.WriteString("#!/bin/bash\n")
	sb.WriteString("set -e\n\n")

	needsDir := hasBody || hasTrace
	if needsDir {
		sb.WriteString("DIR=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\"\n\n")
	}

	sb.WriteString(quoteBashArg(command))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if hasBody && arg == "--data-binary" && i+1 < len(args) {
			sb.WriteString(" \\\n  --data-binary @\"$DIR/" + baseName + ".in.payload\"")
			i++
			continue
		}
		if arg == "--trace" && i+1 < len(args) {
			if hasTrace {
				sb.WriteString(" \\\n  --trace \"$DIR/" + baseName + ".log\"")
			} else {
				sb.WriteString(" \\\n  --trace " + quoteBashArg(args[i+1]))
			}
			i++
			continue
		}
		if (arg == "-X" || arg == "-H" || arg == "--retry") && i+1 < len(args) {
			sb.WriteString(" \\\n  " + arg + " " + quoteBashArg(args[i+1]))
			i++
			continue
		}
		sb.WriteString(" \\\n  " + quoteBashArg(arg))
	}
	sb.WriteString("\n")
	return sb.String()
}
