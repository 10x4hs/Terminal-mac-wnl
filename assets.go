// Package terminalwnl holds files embedded in the terminal-wnl binary.
package terminalwnl

import _ "embed"

// Skill is the agent skill installed by `terminal-wnl skills install`.
//
//go:embed skills/terminal-wnl/SKILL.md
var Skill string
