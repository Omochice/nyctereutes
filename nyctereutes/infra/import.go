package infra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Omochice/nyctereutes/cli"
	"github.com/Omochice/nyctereutes/internal/glab"
	"github.com/Omochice/nyctereutes/internal/infra/manifest"
	"github.com/Omochice/nyctereutes/internal/infra/repository"
)

var (
	errImportNeedsTarget   = errors.New("import requires at least one <owner/project> or :fullpath")
	errSomeImportsFailed   = errors.New("some projects could not be imported")
	errSomeSchedulesUnread = errors.New("some projects were exported without their pipeline schedules")
	errSomeBranchesUnread  = errors.New("some projects were exported without their protected branches")
	errSomePoliciesLeftOut = errors.New("some projects were exported without their container expiration policy")
)

const currentProjectTarget = ":fullpath"

type importCommand struct {
	inout     *cli.ProcInout
	runner    glab.Runner
	schemaRef string
}

// Fetches each named project's basic settings from GitLab and writes them as
// YAML manifests to stdout, separated by "---" and each headed by the schema
// modeline, so an editor validates and completes the export as it is edited.
// Missing projects are reported on stderr and skipped; the run exits non-zero
// when any project failed, and also when a project was exported with its
// schedules left undescribed.
func (c *importCommand) Execute(args []string) error {
	if len(args) == 0 {
		return errImportNeedsTarget
	}

	ctx := context.Background()
	client := repository.NewClient(c.runner)

	emitted, undescribedSchedules, undescribedBranches, undescribedPolicies := 0, 0, 0, 0
	for _, target := range args {
		data, unread := c.document(ctx, client, target)
		if unread.schedules {
			undescribedSchedules++
		}
		if unread.protectedBranches {
			undescribedBranches++
		}
		if unread.expirationPolicy {
			undescribedPolicies++
		}
		if data == nil {
			continue
		}
		if emitted > 0 {
			_, _ = fmt.Fprintln(c.inout.Stdout, "---")
		}
		// Written per document for the reason [manifest.SchemaModeline] gives.
		_, _ = io.WriteString(c.inout.Stdout, manifest.SchemaModeline(c.schemaRef))
		_, _ = c.inout.Stdout.Write(data)
		emitted++
	}

	// A run can fall short both ways at once, and each names a different thing
	// for the reader to go and look at, so neither may mask the other. Joining
	// also keeps both answerable through errors.Is.
	return errors.Join(
		// Every target that did not emit a document failed one of the checks above.
		shortfall(errSomeImportsFailed, len(args)-emitted, len(args)),
		// A document that leaves the schedules undescribed is correct but partial,
		// and a caller redirecting stdout to a file would otherwise see nothing
		// wrong with it.
		shortfall(errSomeSchedulesUnread, undescribedSchedules, len(args)),
		shortfall(errSomeBranchesUnread, undescribedBranches, len(args)),
		shortfall(errSomePoliciesLeftOut, undescribedPolicies, len(args)),
	)
}

func shortfall(reason error, count, total int) error {
	if count == 0 {
		return nil
	}
	return fmt.Errorf("%w: %d of %d", reason, count, total)
}

// The child resources a target was exported without.
// The document is still written, so the export is partial rather than failed.
// A struct, not a bool, so the next resource adds a field here rather than another result of [importCommand.document].
type unreadResources struct {
	schedules         bool
	protectedBranches bool
	expirationPolicy  bool
}

// Builds one target's manifest document, or nil when it cannot be described.
// Each way of failing is reported here and answered with no document.
// That is what keeps one target's failure from ending the run.
// The second result names the child resources the document was built without.
func (c *importCommand) document(
	ctx context.Context, client *repository.Client, target string,
) (data []byte, unread unreadResources) {
	project, ok := c.resolve(ctx, client, target)
	if !ok {
		return nil, unread
	}
	state, err := client.FetchRepository(ctx, project)
	if err != nil {
		// The error already carries "fetch project <owner>/<name>" context.
		c.reportf("%v\n", err)
		return nil, unread
	}
	if state.IsNew {
		c.reportf("project %s not found on GitLab\n", project.FullPath())
		return nil, unread
	}
	// An exported document describes the whole project, so its schedules are
	// always read; a command that only reconciles some settings need not. A read
	// that fails costs them alone, because ending the export here would throw
	// away every setting already read over one child resource.
	schedules, err := client.FetchSchedules(ctx, project)
	if err != nil {
		c.reportf("%v\n", err)
		unread.schedules = true
	} else {
		state.PipelineSchedules = schedules
	}
	branches, err := client.FetchProtectedBranches(ctx, project)
	if err != nil {
		c.reportf("%v\n", err)
		unread.protectedBranches = true
	} else {
		state.ProtectedBranches = branches
	}
	if state.ExpirationPolicyLacksNameRegex() {
		c.reportf("container_expiration_policy of %s is enabled without a name_regex, which no manifest can declare\n",
			project.FullPath())
		unread.expirationPolicy = true
	}
	data, err = manifest.Marshal(repository.ToManifest(state))
	if err != nil {
		c.reportf("marshal %s: %v\n", project.FullPath(), err)
		return nil, unread
	}
	return data, unread
}

// Finds the project a target names, reporting the reason when it names none.
func (c *importCommand) resolve(
	ctx context.Context, client *repository.Client, target string,
) (project manifest.RepositoryMetadata, ok bool) {
	path := target
	if target == currentProjectTarget {
		current, err := client.CurrentProjectPath(ctx)
		if err != nil {
			c.reportf("%v\n", err)
			return manifest.RepositoryMetadata{}, false
		}
		path = current
	}
	project, ok = splitTarget(path)
	if !ok {
		c.reportf("skip %q: not in <owner/project> form\n", path)
	}
	return project, ok
}

// Writes a diagnostic to stderr, whether it reports a failure or a limit on
// what could be described. A write failure there is nothing the command can act
// on: the stream it would use to say so is the one that just failed.
func (c *importCommand) reportf(format string, msgArgs ...any) {
	_, _ = fmt.Fprintf(c.inout.Stderr, format, msgArgs...)
}

// Splits an "<owner>/<project>" target into its owner (which may itself be a
// nested group path) and the trailing project name. A leading or doubled slash
// is rejected so a malformed target is reported as such rather than encoded into
// a bogus path that GitLab answers with a misleading 404.
func splitTarget(target string) (project manifest.RepositoryMetadata, ok bool) {
	i := strings.LastIndex(target, "/")
	if i <= 0 || i == len(target)-1 {
		return manifest.RepositoryMetadata{}, false
	}
	project = manifest.RepositoryMetadata{Owner: target[:i], Name: target[i+1:]}
	if strings.HasPrefix(project.Owner, "/") || strings.HasSuffix(project.Owner, "/") {
		return manifest.RepositoryMetadata{}, false
	}
	return project, true
}
