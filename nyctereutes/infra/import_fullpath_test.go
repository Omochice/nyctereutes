package infra_test

import (
	"strings"
	"testing"
)

func TestInfraImportFullpathExportsTheProjectOfTheCurrentRepository(t *testing.T) {
	runner := importFake(map[string]string{
		":fullpath":     `{"path_with_namespace":"group/proj"}`,
		targetGroupProj: projJSON,
	})
	exit, stdout, stderr := runWithRunner(runner, "infra", "import", ":fullpath")

	if exit != 0 {
		t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
	}
	for _, want := range []string{"name: proj", "owner: group", "a tool"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q\n%s", want, stdout)
		}
	}
}
