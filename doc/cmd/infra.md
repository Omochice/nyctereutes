---
description: Manage GitLab project settings through YAML manifests. Read this before answering questions about the infra command, its manifest keys, or a plan that reports drift nobody expected.
---

# infra

`infra` manages GitLab project settings declaratively through YAML manifests.

## Subcommands

- `infra import` exports the settings of existing GitLab projects as YAML manifests.
- `infra validate` validates manifest files against the schema.
- `infra plan` shows the drift between manifests and live GitLab state.
- `infra apply` applies manifests to live GitLab state after a confirmation prompt.

`infra import` takes `<owner/project>` paths, or `:fullpath` for the project of the current directory.
Each exported document names its JSON Schema, so an editor that reads the `yaml-language-server` modeline completes and checks it.

## What a manifest leaves out

- A setting left out, or set to null, leaves the live setting alone.
- `topics`, `pipeline_schedules` and `protected_branches` each declare a complete set, so an entry missing from the list is removed and an empty list removes them all.
- An attribute left out of a schedule or a protected branch takes its default, except `unprotect_access_level`, which keeps its live value.
- An empty string for a commit message or title template restores GitLab's own default.

## Topics

Declare a topic in the casing GitLab already holds it in.
GitLab shares topics across projects, so plan and apply refuse `Go` where GitLab holds `go`.

## Container image cleanup

`container_expiration_policy` deletes the tags of a project's container images on a schedule.

```yaml
container_expiration_policy:
  enabled: true
  cadence: 7d
  keep_n: 10
  older_than: 30d
  name_regex: .*
  name_regex_keep: v.*
```

This deletes the tags that match `name_regex` and are older than `older_than`, except the newest `keep_n` and those matching `name_regex_keep`.
GitLab never deletes `latest` or a protected tag.

- `enabled: true` requires `name_regex`, `keep_n` and `older_than`.
- `enabled: false` stops the policy and takes no other key.
- Leaving out the whole block does not stop a policy already enabled.
- `keep_n: 0` and `older_than: 0d` turn that limit off, so it protects no tag.

## Pipeline schedules

A schedule is identified by its description, which has to be unique within the project.

- Editing a description deletes the schedule and creates a new one, which loses its variables.
- Variables are not managed: they are never exported, and a `variables` block is refused.
- Leaving out `active` means `true`, which resumes a schedule paused in the web UI.
- Writing a schedule needs the token of the user who created it, with the Maintainer or Owner role, so an apply can be refused after a correct plan.

## Protected branches

A protection is identified by its name, which may be a wildcard such as `release/*`.

| Key                                       | Values                                       | Default      |
| ----------------------------------------- | -------------------------------------------- | ------------ |
| `push_access_level`, `merge_access_level` | `no_one`, `developer`, `maintainer`, `admin` | `maintainer` |
| `unprotect_access_level`                  | `developer`, `maintainer`, `admin`           | None         |
| `allow_force_push`                        | `true`, `false`                              | `false`      |

- A change removes the protection and creates it again, so [the branch is briefly unprotected](../adr/0005-a-protected-branch-is-reconciled-by-recreating-it.md), and stays so if the second step fails.
- After such a failure, turn code owner approval on again in GitLab if the branch had it, because [a re-run cannot restore it](../adr/0007-code-owner-approval-is-carried-through-a-recreate.md).
- `unprotect_access_level` restricts nothing [without an Enterprise licence](../adr/0006-the-unprotect-access-level-is-reconciled-only-where-gitlab-reports-it.md).
- A project's protections are refused when one of them grants access to a user, a group, a custom role or a deploy key, or is inherited from a group.

## Inspired by

This command is inspired by [babarot/gh-infra](https://github.com/babarot/gh-infra).
