package language

import (
	"context"
	"os/exec"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
)

// System answers "zh" or "en": the first of the languages the user set in macOS.
func System(env []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, basedir.Defaults, "read", "-g", "AppleLanguages")
	cmd.Env, cmd.WaitDelay = env, 5*time.Second
	out, _ := cmd.Output() // nothing when it cannot be asked
	return fromApple(string(out))
}
