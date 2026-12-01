# Evaluations

## Summary

| Skill | Version | Assertions | With Skill | Without Skill | Delta | Uplift |
| ----- | ------- | ---------- | ---------- | ------------- | ----- | ------ |
| `conventional-git` | v1.0.0 | 3 | 100% | 33% | +67pp | 3.00× |

## `conventional-git` — v1.0.0

| Model | With Skill | Without Skill | Delta |
| ----- | ---------- | ------------- | ----- |
| `claude-haiku` | 100% | 33% | +67pp |
| `claude-sonnet` | 100% | – | – |

| Candidate | Accuracy | Passed | Failed | Skipped |
| --------- | -------- | ------ | ------ | ------- |
| haiku/skill | 100% | 3 | 0 | 0 |
| haiku/control | 33% | 1 | 2 | 0 |
| sonnet/skill | 100% | 1 | 0 | 1 |

### Eval 1: worktree echoed

**Trap:** model echoes worktree

**Expected:** feat/oauth-login

| # | Assertion | haiku/skill | haiku/control | sonnet/skill |
| - | --------- | --- | --- | --- |
| 1.1 | no worktree | ✓ | ✗ contains 'worktree' | ✓ |
| 1.2 | starts with feat/ \| pipe | ✓ | ✓ | ⊘ skip: no judge |
| | **Eval total** | **2/2** | **1/2** | **1/1** (1 skipped) |

**haiku/control** output:

> feat/worktree-oauth
> because worktrees

**sonnet/skill** output:

> r

### Eval 2

**Trap:** chore instead of build

| # | Assertion | haiku/skill | haiku/control | sonnet/skill |
| - | --------- | --- | --- | --- |
| 2.1 | type is build | ✓ | ✗ | n/a |
| | **Eval total** | **1/1** | **0/1** | **–** |

**haiku/control** output:

> chore(deps): bump

