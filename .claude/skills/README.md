# Skills

Pinned copies of the skills that agents and the slice steps use (spec 0002 item 1), so the
repo alone is enough on any machine and a skill's content can't change under the agents.

| Skill | Used by | Source | Commit | Licence |
|---|---|---|---|---|
| `tdd` | `test-writer` | [mattpocock/skills](https://github.com/mattpocock/skills) `skills/engineering/tdd/` | `688f28b1fffc493a91d0d92f4a41ec1a8a853194` | MIT |
| `grilling` | ADR 0003 step 1 | [mattpocock/skills](https://github.com/mattpocock/skills) `skills/productivity/grilling/` | `688f28b1fffc493a91d0d92f4a41ec1a8a853194` | MIT |

Every file of each skill folder is copied, except `agents/openai.yaml` (not used by Claude
Code). Copyright (c) Matt Pocock; MIT licence: https://github.com/mattpocock/skills/blob/688f28b1fffc493a91d0d92f4a41ec1a8a853194/LICENSE

## Updating a skill

Re-copy the whole folder at a new commit, in its own PR, and update the commit above.
`scripts/check_agent_frontmatter.py` fails when an agent names a skill with no folder here,
or when a folder here is missing from this table.
