# Design references (documentation snapshots only)

These files are **markdown excerpts fetched on 2026-12-28** from the public repositories named in the design-tools thread, for UI review of Mist. They are reference material, not executable skills.

**Handling rules**

- Nothing here is installed as an agent skill. No `SKILL.md` names, no `hooks`, no scripts, no binaries were copied.
- Do not execute anything in this folder. Files here are plain `.md` only.
- Upstream repos that ship hooks/scripts were deliberately **not** mirrored: `taste-skill` (its frontmatter defines a shell `Stop` hook), `impeccable` (ships `hooks.json` + browser scripts; only its SKILL text was read, not copied as a skill), `ui-ux-pro-max` (Python/Node tools), `no-slop-design` (Python scripts), `hallmark` (Node scripts), `affectui` (npx shadcn remote registry). The sources below were copied as documentation only.

## Sources

| file | source repo | license | notes |
|---|---|---|---|
| `anthropics-frontend-design.md` | github.com/anthropics/skills `skills/frontend-design/SKILL.md` | see repo LICENSE (official Anthropic) | used as primary direction check; lists current AI design clusters |
| `no-slop-ui.md` | github.com/LeoStehlik/no-slop-ui | MIT | operational UI rules |
| `no-slop-ui-banned-patterns.md` | same, `references/banned-patterns.md` | MIT | concrete banned patterns |
| `no-slop-ui-review-checklist.md` | same, `examples/review-checklist.md` | MIT | review checklist |
| `emil-ui-cheatsheet.md` | github.com/emilkowalski/skills `ui-cheatsheet.md` | MIT | small UI fixes table |
| `emil-design-eng.md` | same, `skills/emil-design-eng/SKILL.md` | MIT | motion decision rules |
| `emil-improve-animations.md` | same, `skills/improve-animations/SKILL.md` | MIT | motion audit workflow |
| `emil-motion-rules.md` | same, `skills/improve-animations/RULES.md` | MIT | curves/durations |
| `impeccable.md` | github.com/pbakaus/impeccable `.claude/skills/impeccable/SKILL.md` | Apache-2.0 | modes, craft floor, commands; scripts/hooks not copied |
| `design-anti-slop.md` | github.com/prathameshagrawal/design-anti-slop `skills/design-anti-slop/SKILL.md` | no license declared | read-only reference for the 3-layer audit; do not redistribute |
| `ui-ux-pro-max.md` | github.com/nextlevelbuilder/ui-ux-pro-max-skill `.claude/skills/ui-ux-pro-max/SKILL.md` | MIT | priority table/checklists; search scripts not copied |
| `no-slop-design.md` | github.com/agshinrajabov/no-slop-design `SKILL.md` | MIT | design-first workflow; scripts not copied |
| `hallmark.md` | github.com/Nutlope/hallmark `skills/hallmark/SKILL.md` | MIT | mostly landing pages; skimmed only |

Snapshots are for local reference. If any excerpt is reused beyond internal review, follow the upstream license (notably `design-anti-slop` has no license file, so treat it as read-only notes).
