package browserfriend

import _ "embed" // the skill

// Skill is the agent skill that teaches an agent to use browserfriend from a shell
// (skills/browserfriend/SKILL.md, also where skill installers find it). It points the agent to
// browserfriend skill, which gives the full guide for the version installed.
//
//go:embed skills/browserfriend/SKILL.md
var Skill string
