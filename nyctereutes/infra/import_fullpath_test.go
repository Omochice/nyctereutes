package infra_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Omochice/nyctereutes/internal/glab"
)

func TestInfraImportFullpathExportsTheProjectOfTheCurrentRepository(t *testing.T) {
	for _, project := range []struct{ path, owner, name string }{
		{path: targetGroupProj, owner: "group", name: "proj"},
		{path: "group/sub/proj", owner: "group/sub", name: "proj"},
	} {
		t.Run(project.path, func(t *testing.T) {
			runner := importFake(map[string]string{
				":fullpath":  `{"path_with_namespace":"` + project.path + `"}`,
				project.path: projJSON,
			})
			exit, stdout, stderr := runWithRunner(runner, "infra", "import", ":fullpath")

			if exit != 0 {
				t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
			}
			for _, want := range []string{"name: " + project.name + "\n", "owner: " + project.owner + "\n", "a tool"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout missing %q\n%s", want, stdout)
				}
			}
		})
	}
}

func TestInfraImportContinuesPastAnUnresolvableFullpath(t *testing.T) {
	const reason = "unable to expand placeholder in path: no git remotes found"
	fake := importFake(map[string]string{targetGroupProj: projJSON})
	runner := glab.RunnerFunc(func(ctx context.Context, args ...string) ([]byte, error) {
		if slices.Contains(args, "projects/:fullpath") {
			return nil, errors.New(reason)
		}
		return fake.Run(ctx, args...)
	})
	exit, stdout, stderr := runWithRunner(runner, "infra", "import", ":fullpath", targetGroupProj)

	if exit != 1 {
		t.Errorf("exit = %d, want 1 when :fullpath cannot be resolved", exit)
	}
	if !strings.Contains(stdout, "name: proj") {
		t.Errorf("the other project should still be exported\n%s", stdout)
	}
	if !strings.Contains(stderr, reason) {
		t.Errorf("glab's reason should be reported on stderr\n%s", stderr)
	}
}
