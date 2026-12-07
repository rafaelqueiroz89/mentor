// Package mentor holds assets shared by the Mentor service, such as the embedded skill graph.
package mentor

import _ "embed"

// SkillsJSON is the skill graph from the challenge starter kit, embedded at build time so the
// binary runs from any working directory.
//
//go:embed skills.json
var SkillsJSON []byte
