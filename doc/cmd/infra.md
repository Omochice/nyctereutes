---
description: Manage GitLab project settings through YAML manifests. Read this before answering questions about the infra command, its manifest keys, or a plan that reports drift nobody expected.
---

# infra

`infra` manages GitLab project settings declaratively through YAML manifests.
The manifests are the source of truth, and every change to GitLab is previewed before it is made.

## Subcommands

- `infra import` exports the settings of existing GitLab projects as YAML manifests.
- `infra validate` validates manifest files against the schema.
- `infra plan` shows the drift between manifests and live GitLab state.
- `infra apply` applies manifests to live GitLab state after a confirmation prompt.

## Import targets

Each argument of `infra import` is an `<owner/project>` path, or `:fullpath` for the project of the git repository in the current directory.
`:fullpath` is recognized only as a whole argument, and it can be given alongside paths.
glab resolves it, so the remote and host it picks are the ones glab uses.
When it cannot be resolved, the reason is reported on stderr and the other targets are still exported.
The run then exits non-zero.

## Rules every setting follows

- A setting left out of the manifest leaves the live setting alone.
- A null reads as a setting left out.
- `topics`, `pipeline_schedules` and `protected_branches` each declare a complete set, so an empty list removes everything the project holds.
- When one of those three sets is refused, the project's other settings are still planned and applied.

The entries of `pipeline_schedules` and `protected_branches` differ in one way: an attribute left out of an entry takes a default, which their sections name.

`infra import` writes `pipeline_schedules: []` for a project without schedules.
Committing that document declares that none may be added.

## The manifest schema

`infra import` heads every document with a `yaml-language-server` modeline naming the JSON Schema this repository publishes.
An editor that understands it completes keys and values, and reports an unknown key, a wrong type or a missing field as you type.
The line is repeated after each `---`, because an editor reads it per document.

The URL names the sources the exporting build was made from.

| Build                  | Named in the URL  |
| ---------------------- | ----------------- |
| Knows its own revision | That revision     |
| Release                | Its tag           |
| Knows neither          | `refs/heads/main` |

Nothing updates the line afterwards, so import the project again to move to a newer schema.

The schema is derived from the types the commands parse with, but it does not replace `infra validate`.

- It cannot relate one part of a document to another, so an editor accepts two schedules with the same description.
- It reports an explicit null as a wrong type, while the commands accept one.

## Topics

A topic has to be declared in the casing GitLab holds it in.
GitLab shares one record per topic across an organization, and a name written to a project resolves to that record whatever its casing.
Only an administrator can change its casing, through the topics API, and the change shows on every project carrying the topic.

A manifest declaring `Go` where GitLab holds `go` is therefore refused by plan and apply, in an error naming both spellings.
Writing it would succeed and leave `go` in place.

A declared topic the project does not carry yet is looked up through the topics API, with one request per topic.
A lookup that fails is reported and leaves the topics unplanned.

The lookup has three limits.

- GitLab marks the topics API as Beta.
- It answers for the organization the request resolves to, so a project in another organization is checked against the wrong topics.
- It reads the first hundred results of a search for the name, so a topic listed past them counts as not held and its update is planned as written.

## Container image cleanup

`container_expiration_policy` is GitLab's cleanup policy, which deletes the tags of a project's container images on a schedule.

```yaml
container_expiration_policy:
  enabled: true
  cadence: 7d
  keep_n: 10
  older_than: 30d
  name_regex: .*
  name_regex_keep: v.*
```

An enabled policy deletes a tag only when all of these hold.

- `name_regex` matches it.
- `name_regex_keep` does not match it.
- It is not among the newest `keep_n`.
- It is older than `older_than`.
- It is neither `latest` nor a protected tag.

`enabled` is required, and it decides what else the block holds.

| `enabled` | Other keys                                                                                         |
| --------- | -------------------------------------------------------------------------------------------------- |
| `true`    | `name_regex`, `keep_n` and `older_than` are required, `cadence` and `name_regex_keep` are optional |
| `false`   | None                                                                                               |

`keep_n: 0` protects no tag for being new, and `older_than: 0d` protects none for its age.
GitLab holds null for both.

Leaving out the whole block does not stop a policy already enabled in GitLab.
`enabled: false` is what stops it.

`infra apply` sends every key that differs in one request, so GitLab takes all of them or none.

## Pipeline schedules

A schedule is identified by its description, as [ADR-003](../adr/0003-a-schedule-is-identified-by-its-description.md) records.

- Editing a description removes the old schedule and creates a new one, which loses its id and everything GitLab keeps against that id.
- A project holding two schedules with the same description is refused by import, plan and apply, in an error naming both ids.

An attribute left out takes the value GitLab defaults on create.
For `active` that is `true`, so applying a schedule without `active: false` resumes one somebody paused in the web UI.

### Variables

A schedule's variables stay out of the manifest, as [ADR-001](../adr/0001-pipeline-schedule-variables-out-of-the-manifest.md) records.
They are not exported, and a `variables` block is refused as an unknown field.

Removing a schedule destroys its variables, so a planned removal lists their keys.
Their values are never read.
GitLab shows the keys only to a Maintainer, an Owner or the schedule's creator.
For anyone else the plan warns and still shows the removal.

### Permissions

Writing a schedule needs a token that holds the Maintainer or Owner role and belongs to the user who created the schedule.
Reading one needs only access to the project, so a plan can be correct and its apply refused.

## Protected branches

A protection is identified by its name.
The name may be a wildcard such as `release/*`, and it need not match an existing branch.

GitLab protects the default branch of every new project, so an export nearly always holds a `protected_branches` entry.
Emptying the list unprotects every branch.

### Attributes

Besides its `name`, an entry holds the following attributes.

| Key                                       | Values                                       | When left out          |
| ----------------------------------------- | -------------------------------------------- | ---------------------- |
| `push_access_level`, `merge_access_level` | `no_one`, `developer`, `maintainer`, `admin` | `maintainer`           |
| `unprotect_access_level`                  | `developer`, `maintainer`, `admin`           | The live value is kept |
| `allow_force_push`                        | `true`, `false`                              | `false`                |

A role is a floor, so `developer` admits maintainers too.
`admin` is an instance administrator, which only a self-managed instance has.

### Changing a protection

A change removes the protection and creates it again, as [ADR-005](../adr/0005-a-protected-branch-is-reconciled-by-recreating-it.md) records.

- The branch is unprotected between the two calls.
- The protection's id changes, and anything GitLab keeps against the old id is lost.
- When the second call fails, apply reports that the branch was left unprotected.

`code_owner_approval_required` is not a manifest key, but a recreate carries its live value over, as [ADR-007](../adr/0007-code-owner-approval-is-carried-through-a-recreate.md) records.
After a failed second call that value is gone, so turn the setting on again in GitLab once a re-run has protected the branch.

### Who may unprotect

`unprotect_access_level` depends on the GitLab edition, as [ADR-006](../adr/0006-the-unprotect-access-level-is-reconciled-only-where-gitlab-reports-it.md) records.

| Edition                      | Reports the level | Enforces the level                       |
| ---------------------------- | ----------------- | ---------------------------------------- |
| Community                    | No                | No                                       |
| Enterprise without a licence | Yes               | No                                       |
| Enterprise with a licence    | Yes               | Yes, according to GitLab's documentation |

Where the level is not enforced, the Maintainer role decides.
Where it is not reported, an export leaves the key out, and a declared level is ignored with a warning from `infra plan`.
`infra validate` cannot tell, because the document does not say which edition it is for.

### Grants the manifest cannot name

A project is refused its protections when one of them holds a grant no role describes.

- A user, a group, a custom role or a deploy key on any of the three access lists.
- A protection inherited from a group.

Reading such a grant as a role would revoke it on the next apply.
A deploy key with push access is the one a project on the free tier can hold.

## Inspired by

This command is inspired by [babarot/gh-infra](https://github.com/babarot/gh-infra).
