package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	goyaml "github.com/goccy/go-yaml"

	"github.com/Omochice/nyctereutes/internal/glab"
	"github.com/Omochice/nyctereutes/internal/infra/manifest"
)

const (
	sampleDescription = "a tool"
	visibilityPrivate = "private"
	levelEnabled      = "enabled"
	levelDisabled     = "disabled"
	ownerGroup        = "group"
	nameProj          = "proj"
)

const sampleProjectJSON = `{"description":"a tool","visibility":"private","topics":["go","cli"],"archived":true,` +
	`"issues_access_level":"enabled","merge_requests_access_level":"private","wiki_access_level":"disabled",` +
	`"builds_access_level":"enabled","snippets_access_level":"enabled","container_registry_access_level":"private"}`

// The glab runner wraps a classified 404 with glab.ErrNotFound; the fake
// mirrors that so the consumer is exercised through errors.Is, not the text.
var errGlab404 = fmt.Errorf("%w: glab api projects/x: exit status 1\n404 Project Not Found", glab.ErrNotFound)

// The GraphQL response body for the isCatalogResource query FetchRepository
// makes after the REST fetch.
func graphqlCatalogJSON(isResource bool) string {
	return fmt.Sprintf(`{"data":{"project":{"isCatalogResource":%t}}}`, isResource)
}

// A fake glab that answers both calls FetchRepository makes: the GraphQL
// catalog query and, for every other argument set, the REST project fetch.
func fakeRunner(projectJSON string, catalog bool) glab.RunnerFunc {
	return func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "graphql" {
			return []byte(graphqlCatalogJSON(catalog)), nil
		}
		return []byte(projectJSON), nil
	}
}

// wantPtr fails the test unless got points to want.
func wantPtr[Value ~string](t *testing.T, name string, got *Value, want string) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = nil, want %q", name, want)
		return
	}
	if string(*got) != want {
		t.Errorf("%s = %q, want %q", name, string(*got), want)
	}
}

// Records the args of the project request alone, which is the one these tests
// assert on; the catalog query is answered but not recorded.
func projectRecordingRunner(gotArgs *[]string) glab.RunnerFunc {
	return func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "graphql" {
			return []byte(graphqlCatalogJSON(false)), nil
		}
		*gotArgs = args
		return []byte(sampleProjectJSON), nil
	}
}

func TestFetchRepositoryParsesSettings(t *testing.T) {
	var gotArgs []string

	state, err := NewClient(projectRecordingRunner(&gotArgs)).
		FetchRepository(context.Background(), manifest.RepositoryMetadata{Owner: "group/sub", Name: "proj"})
	if err != nil {
		t.Fatalf("FetchRepository: %v", err)
	}
	if state.IsNew {
		t.Errorf("IsNew = true, want false for an existing project")
	}
	if state.Archived == nil || !*state.Archived {
		t.Errorf("archived = false, want true")
	}
	if want := "api projects/group%2Fsub%2Fproj"; strings.Join(gotArgs, " ") != want {
		t.Errorf("glab args = %v, want %q", gotArgs, want)
	}

	for _, check := range []struct{ name, got, want string }{
		{"description", string(state.Description), sampleDescription},
		{"visibility", string(state.Visibility), visibilityPrivate},
		{"topics", strings.Join(state.Topics, ","), "go,cli"},
		{"issues", string(state.IssuesAccessLevel), levelEnabled},
		{"wiki", string(state.WikiAccessLevel), levelDisabled},
		{"builds", string(state.BuildsAccessLevel), levelEnabled},
		{"container_registry", string(state.ContainerRegistryAccessLevel), visibilityPrivate},
	} {
		if check.got != check.want {
			t.Errorf("%s = %q, want %q", check.name, check.got, check.want)
		}
	}
}

// The catalog status is not on the REST response, so FetchRepository reads it
// over GraphQL addressing the project by its raw (unencoded) fullPath and
// carries the result on CurrentState.
func TestFetchRepositoryReadsCatalogResource(t *testing.T) {
	var graphqlArgs []string
	runner := glab.RunnerFunc(func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "graphql" {
			graphqlArgs = args
			return []byte(graphqlCatalogJSON(true)), nil
		}
		return []byte(sampleProjectJSON), nil
	})

	state, err := NewClient(runner).FetchRepository(
		context.Background(), manifest.RepositoryMetadata{Owner: "group/sub", Name: "proj"},
	)
	if err != nil {
		t.Fatalf("FetchRepository: %v", err)
	}
	if !state.CatalogResource {
		t.Errorf("CatalogResource = false, want true")
	}
	if want := "fullPath=group/sub/proj"; !slices.Contains(graphqlArgs, want) {
		t.Errorf("graphql args = %v, want an unencoded %q", graphqlArgs, want)
	}
}

// A GraphQL response with a null project (HTTP 200, no top-level errors) is not
// a catalog resource by default; surfacing it as an error keeps a project the
// REST fetch resolved from silently exporting a wrong ci_catalog value.
func TestFetchRepositoryErrorsOnNullCatalogProject(t *testing.T) {
	runner := glab.RunnerFunc(func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "graphql" {
			return []byte(`{"data":{"project":null}}`), nil
		}
		return []byte(sampleProjectJSON), nil
	})

	_, err := NewClient(runner).FetchRepository(
		context.Background(), manifest.RepositoryMetadata{Owner: ownerGroup, Name: nameProj},
	)
	if err == nil {
		t.Fatal("FetchRepository should error on a null catalog project, got nil")
	}
	if !errors.Is(err, errCatalogProjectMissing) {
		t.Errorf("error = %v, want it to wrap errCatalogProjectMissing", err)
	}
}

// A 404 on the REST fetch returns a new project before the catalog query runs,
// so a missing project makes no GraphQL call.
func TestFetchRepositoryNotFoundIsNew(t *testing.T) {
	runner := glab.RunnerFunc(func(_ context.Context, _ ...string) ([]byte, error) {
		return nil, errGlab404
	})

	state, err := NewClient(runner).FetchRepository(
		context.Background(), manifest.RepositoryMetadata{Owner: "group", Name: "missing"},
	)
	if err != nil {
		t.Fatalf("FetchRepository should not error on 404, got %v", err)
	}
	if !state.IsNew {
		t.Errorf("IsNew = false, want true for a missing project")
	}
}

// A fetch failure that is not the classified not-found sentinel must surface
// as an error, even when its text happens to contain "404": only errors.Is
// against glab.ErrNotFound, not a substring match, may stand in for a missing
// project.
func TestFetchRepositoryUnclassifiedErrorSurfaces(t *testing.T) {
	unrelated := errors.New("glab api projects/x: exit status 1\nfailed after 404 retries")
	runner := glab.RunnerFunc(func(_ context.Context, _ ...string) ([]byte, error) {
		return nil, unrelated
	})

	_, err := NewClient(runner).FetchRepository(
		context.Background(), manifest.RepositoryMetadata{Owner: "group", Name: "proj"},
	)
	if err == nil {
		t.Fatal("FetchRepository should surface an unclassified error, got nil")
	}
	if !errors.Is(err, unrelated) {
		t.Errorf("FetchRepository error = %v, want it to wrap the unclassified cause", err)
	}
}

func TestToManifest(t *testing.T) {
	state := &CurrentState{
		Owner: ownerGroup,
		Name:  nameProj,
		rawProject: rawProject{
			Description:       sampleDescription,
			Archived:          new(true),
			Visibility:        visibilityPrivate,
			Topics:            []string{"go"},
			IssuesAccessLevel: levelEnabled,
			WikiAccessLevel:   levelDisabled,
		},
	}

	doc := ToManifest(state)

	if doc.APIVersion != manifest.APIVersion {
		t.Errorf("apiVersion = %q, want %q", doc.APIVersion, manifest.APIVersion)
	}
	if doc.Kind != manifest.KindRepository {
		t.Errorf("kind = %q, want %q", doc.Kind, manifest.KindRepository)
	}
	if (doc.Metadata != manifest.RepositoryMetadata{Name: nameProj, Owner: ownerGroup}) {
		t.Errorf("metadata = %+v, want name=proj owner=group", doc.Metadata)
	}
	wantPtr(t, "spec.description", doc.Spec.Description, sampleDescription)
	if doc.Spec.Archived == nil || !*doc.Spec.Archived {
		t.Errorf("spec.archived = %v, want true", doc.Spec.Archived)
	}
	if doc.Spec.Features == nil {
		t.Fatal("spec.features = nil, want populated")
	}
	wantPtr(t, "features.issues", doc.Spec.Features.Issues, levelEnabled)
	wantPtr(t, "features.wiki", doc.Spec.Features.Wiki, levelDisabled)
	// An access level not returned by GitLab is omitted rather than emitted empty.
	if doc.Spec.Features.Snippets != nil {
		t.Errorf("features.snippets = %v, want nil when the access level is absent", doc.Spec.Features.Snippets)
	}
}

func TestToManifestExportsAutomaticRebaseOnlyWhereItTakesEffect(t *testing.T) {
	enabled := true
	cases := []struct {
		method   reported
		exported bool
	}{
		{"merge", false},
		{"rebase_merge", true},
		{"ff", true},
		{"", false},
	}
	for _, testCase := range cases {
		t.Run(string(testCase.method), func(t *testing.T) {
			doc := ToManifest(&CurrentState{
				rawProject: rawProject{MergeMethod: testCase.method, AutomaticRebaseEnabled: &enabled},
			})
			if got := doc.Spec.AutomaticRebaseEnabled != nil; got != testCase.exported {
				t.Errorf("exported = %v, want %v", got, testCase.exported)
			}
		})
	}
}

// isCatalogResource is always reported over GraphQL, so import emits ci_catalog
// for both states rather than omitting it the way an absent REST boolean is.
func TestToManifestEmitsCatalogResource(t *testing.T) {
	for _, want := range []bool{true, false} {
		doc := ToManifest(&CurrentState{
			Owner:           ownerGroup,
			Name:            nameProj,
			CatalogResource: want,
			rawProject:      rawProject{Description: sampleDescription},
		})
		if doc.Spec.CICatalog == nil || *doc.Spec.CICatalog != want {
			t.Errorf("spec.ci_catalog = %v, want %v", doc.Spec.CICatalog, want)
		}
	}
}

func TestToManifestOmitsFeaturesWhenAllEmpty(t *testing.T) {
	doc := ToManifest(&CurrentState{
		Owner:      ownerGroup,
		Name:       nameProj,
		rawProject: rawProject{Visibility: visibilityPrivate},
	})
	if doc.Spec.Features != nil {
		t.Errorf("spec.features = %v, want nil when no access level was reported", doc.Spec.Features)
	}
}

type featureAccessLevel struct {
	apiField string
	yamlKey  string
}

// Every GitLab *_access_level field and its spec.features key, in the
// settings-UI display order the manifest emits. Shared by the mapping and the
// key-order tests so the 20 pairs are declared once.
func featureAccessLevels() []featureAccessLevel {
	return []featureAccessLevel{
		{"issues_access_level", "issues"},
		{"repository_access_level", "repository"},
		{"merge_requests_access_level", "merge_requests"},
		{"forking_access_level", "forking"},
		{"builds_access_level", "ci"},
		{"container_registry_access_level", "container_registry"},
		{"analytics_access_level", "analytics"},
		{"requirements_access_level", "requirements"},
		{"security_and_compliance_access_level", "security_and_compliance"},
		{"wiki_access_level", "wiki"},
		{"snippets_access_level", "snippets"},
		{"package_registry_access_level", "package_registry"},
		{"model_experiments_access_level", "model_experiments"},
		{"model_registry_access_level", "model_registry"},
		{"pages_access_level", "pages"},
		{"monitor_access_level", "monitor"},
		{"environments_access_level", "environments"},
		{"feature_flags_access_level", "feature_flags"},
		{"infrastructure_access_level", "infrastructure"},
		{"releases_access_level", "releases"},
	}
}

// exportYAML runs the import pipeline against a fake glab that returns
// projectJSON, and returns the manifest YAML it produces.
func exportYAML(t *testing.T, projectJSON string) string {
	t.Helper()
	state, err := NewClient(fakeRunner(projectJSON, false)).FetchRepository(
		context.Background(), manifest.RepositoryMetadata{Owner: ownerGroup, Name: nameProj},
	)
	if err != nil {
		t.Fatalf("FetchRepository: %v", err)
	}

	out, err := manifest.Marshal(ToManifest(state))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(out)
}

// Each GitLab *_access_level toggle must round-trip to its own spec.features key.
// One toggle can differ from the naming pattern (ci maps to builds_access_level),
// so each mapping is isolated: only the field under test is present in the API
// response, and the emitted features block must contain exactly that one key.
func TestFetchRepositoryMapsEachFeatureAccessLevel(t *testing.T) {
	for _, feature := range featureAccessLevels() {
		t.Run(feature.yamlKey, func(t *testing.T) {
			out := exportYAML(t, fmt.Sprintf(`{"visibility":"private","%s":"enabled"}`, feature.apiField))

			var doc struct {
				Spec struct {
					Features map[string]string `yaml:"features"`
				} `yaml:"spec"`
			}
			if err := goyaml.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatalf("unmarshal: %v\n%s", err, out)
			}
			if got := len(doc.Spec.Features); got != 1 {
				t.Fatalf("spec.features has %d keys, want exactly 1 (%q)\n%s", got, feature.yamlKey, out)
			}
			if got := doc.Spec.Features[feature.yamlKey]; got != levelEnabled {
				t.Errorf("spec.features.%s = %q, want %q\n%s", feature.yamlKey, got, levelEnabled, out)
			}
		})
	}
}

// pages_access_level and package_registry_access_level are the two toggles that
// also accept "public" (the UI labels the latter "Allow anyone to pull from
// Package Registry"). Access levels are stored and emitted as raw strings, so
// this value must survive untouched rather than being restricted to the
// three-value set the others use.
func TestToManifestPreservesPublicAccessLevel(t *testing.T) {
	doc := ToManifest(&CurrentState{
		Owner: ownerGroup,
		Name:  nameProj,
		rawProject: rawProject{
			PagesAccessLevel:           "public",
			PackageRegistryAccessLevel: "public",
		},
	})
	if doc.Spec.Features == nil {
		t.Fatal("spec.features = nil, want populated")
	}
	wantPtr(t, "features.pages", doc.Spec.Features.Pages, "public")
	wantPtr(t, "features.package_registry", doc.Spec.Features.PackageRegistry, "public")
}

// The two cases mirror true/false so a swapped mapping between the fields
// cannot pass, and false must survive export as an intentional setting.
func TestFetchRepositoryMapsVisibilityBooleans(t *testing.T) {
	cases := []struct {
		name        string
		projectJSON string
		want        []string
	}{
		{
			name:        "request_access_enabled_true",
			projectJSON: `{"visibility":"private","request_access_enabled":true,"enforce_auth_checks_on_uploads":false}`,
			want:        []string{"request_access_enabled: true", "enforce_auth_checks_on_uploads: false"},
		},
		{
			name:        "enforce_auth_checks_on_uploads_true",
			projectJSON: `{"visibility":"private","request_access_enabled":false,"enforce_auth_checks_on_uploads":true}`,
			want:        []string{"request_access_enabled: false", "enforce_auth_checks_on_uploads: true"},
		},
		{
			name:        "automatic_rebase_enabled_true",
			projectJSON: `{"visibility":"private","merge_method":"ff","automatic_rebase_enabled":true}`,
			want:        []string{"automatic_rebase_enabled: true"},
		},
		{
			name:        "automatic_rebase_enabled_false",
			projectJSON: `{"visibility":"private","merge_method":"ff","automatic_rebase_enabled":false}`,
			want:        []string{"automatic_rebase_enabled: false"},
		},
		{
			name: "merge_checks_pipeline_and_discussions_on",
			projectJSON: `{"visibility":"private","only_allow_merge_if_pipeline_succeeds":true,` +
				`"allow_merge_on_skipped_pipeline":false,"only_allow_merge_if_all_discussions_are_resolved":true}`,
			want: []string{
				"only_allow_merge_if_pipeline_succeeds: true",
				"allow_merge_on_skipped_pipeline: false",
				"only_allow_merge_if_all_discussions_are_resolved: true",
			},
		},
		{
			name: "merge_checks_skipped_pipeline_on",
			projectJSON: `{"visibility":"private","only_allow_merge_if_pipeline_succeeds":false,` +
				`"allow_merge_on_skipped_pipeline":true,"only_allow_merge_if_all_discussions_are_resolved":false}`,
			want: []string{
				"only_allow_merge_if_pipeline_succeeds: false",
				"allow_merge_on_skipped_pipeline: true",
				"only_allow_merge_if_all_discussions_are_resolved: false",
			},
		},
	}

	for _, attr := range cases {
		t.Run(attr.name, func(t *testing.T) {
			out := exportYAML(t, attr.projectJSON)
			for _, want := range attr.want {
				if !strings.Contains(out, want) {
					t.Errorf("yaml missing %q\n%s", want, out)
				}
			}
		})
	}
}

// exportSpec runs the import pipeline against a fake glab that returns
// projectJSON, and returns the emitted YAML together with its decoded spec
// block.
func exportSpec(t *testing.T, projectJSON string) (string, map[string]any) {
	t.Helper()
	out := exportYAML(t, projectJSON)

	var doc struct {
		Spec map[string]any `yaml:"spec"`
	}
	if err := goyaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	return out, doc.Spec
}

// Each commit/description template must round-trip to its own spec key: one
// template per case, so a swapped mapping between them cannot pass. The
// non-selected templates are explicit null — GitLab's wire format for an
// unset template — which must be omitted rather than exported as empty.
func TestFetchRepositoryMapsMergeTemplates(t *testing.T) {
	templates := []string{
		"suggestion_commit_message", "merge_commit_template", "squash_commit_template",
		"mr_default_title_template", "merge_requests_template",
	}
	for _, field := range templates {
		t.Run(field, func(t *testing.T) {
			attrs := make([]string, 0, 1+len(templates))
			attrs = append(attrs, `"visibility":"private"`)
			for _, key := range templates {
				value := "null"
				if key == field {
					value = `"%{title}"`
				}
				attrs = append(attrs, fmt.Sprintf("%q:%s", key, value))
			}
			out, spec := exportSpec(t, "{"+strings.Join(attrs, ",")+"}")
			if got := spec[field]; got != "%{title}" {
				t.Errorf("spec.%s = %v, want %q\n%s", field, got, "%{title}", out)
			}
			for _, other := range templates {
				if _, ok := spec[other]; other != field && ok {
					t.Errorf("spec.%s present, want only %s set\n%s", other, field, out)
				}
			}
		})
	}
}

// Templates hold multiline text, which must survive the YAML round trip
// byte for byte.
func TestFetchRepositoryPreservesMultilineTemplate(t *testing.T) {
	out := exportYAML(t, `{"visibility":"private","merge_commit_template":"%{title}\n\n%{description}"}`)

	var doc struct {
		Spec struct {
			MergeCommitTemplate string `yaml:"merge_commit_template"`
		} `yaml:"spec"`
	}
	if err := goyaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if want := "%{title}\n\n%{description}"; doc.Spec.MergeCommitTemplate != want {
		t.Errorf("spec.merge_commit_template = %q, want %q\n%s", doc.Spec.MergeCommitTemplate, want, out)
	}
}

// Free-text fields edited in the GitLab web UI are stored with CRLF line
// endings, and goyaml writes such values out with CR in the YAML byte stream
// itself, so the emitted document gets mixed line endings. A bare CR counts
// too: goyaml treats it as multiline content and would emit it into a literal
// block. The raw output is asserted because reparsing normalizes line breaks
// and would hide the CR. One field per case so a field skipped by the
// normalization cannot pass.
func TestFetchRepositoryNormalizesCRLFToLF(t *testing.T) {
	fields := []string{
		"description", "suggestion_commit_message", "merge_commit_template", "squash_commit_template",
		"merge_requests_template",
	}
	for _, field := range fields {
		t.Run(field, func(t *testing.T) {
			out, spec := exportSpec(t, fmt.Sprintf(`{"visibility":"private","%s":"a\r\nb\rc"}`, field))

			if strings.Contains(out, "\r") || strings.Contains(out, `\r`) {
				t.Errorf("yaml carries CR for %s\n%q", field, out)
			}
			if got := spec[field]; got != "a\nb\nc" {
				t.Errorf("spec.%s = %q, want %q\n%s", field, got, "a\nb\nc", out)
			}
		})
	}
}

// An empty repository has no default branch, so GitLab reports null and the
// key must be omitted rather than emitted empty.
func TestFetchRepositoryMapsDefaultBranch(t *testing.T) {
	out, spec := exportSpec(t, `{"visibility":"private","default_branch":"trunk"}`)
	if got := spec["default_branch"]; got != "trunk" {
		t.Errorf("spec.default_branch = %v, want %q\n%s", got, "trunk", out)
	}

	out, spec = exportSpec(t, `{"visibility":"private","default_branch":null}`)
	if got, ok := spec["default_branch"]; ok {
		t.Errorf("spec.default_branch = %v, want the key omitted for an empty repository\n%s", got, out)
	}
}

// GitLab reports a merge_method for every project, so a declared value must
// round-trip; a response lacking the field (only in tests) must omit the key
// rather than emit an empty string the enum would reject on re-import.
func TestFetchRepositoryMapsMergeMethod(t *testing.T) {
	out, spec := exportSpec(t, `{"visibility":"private","merge_method":"ff"}`)
	if got := spec["merge_method"]; got != "ff" {
		t.Errorf("spec.merge_method = %v, want %q\n%s", got, "ff", out)
	}

	out, spec = exportSpec(t, `{"visibility":"private"}`)
	if got, ok := spec["merge_method"]; ok {
		t.Errorf("spec.merge_method = %v, want the key omitted when the API did not report it\n%s", got, out)
	}
}

func TestFetchRepositoryMapsSquashOption(t *testing.T) {
	out, spec := exportSpec(t, `{"visibility":"private","squash_option":"default_off"}`)
	if got := spec["squash_option"]; got != "default_off" {
		t.Errorf("spec.squash_option = %v, want %q\n%s", got, "default_off", out)
	}

	out, spec = exportSpec(t, `{"visibility":"private"}`)
	if got, ok := spec["squash_option"]; ok {
		t.Errorf("spec.squash_option = %v, want the key omitted when the API did not report it\n%s", got, out)
	}
}

// A project response without a visibility must omit the key rather than emit
// `visibility: ""`: the empty string is not a member of the Visibility enum,
// so emitting it would fail Marshal's round-trip verification and break the
// import of that project.
func TestFetchRepositoryOmitsVisibilityWhenAbsent(t *testing.T) {
	out := exportYAML(t, `{"description":"d"}`)
	if strings.Contains(out, "visibility") {
		t.Errorf("yaml contains visibility, want it omitted when the API did not report it\n%s", out)
	}
}

// A boolean attribute the API did not return must be omitted, not emitted as
// false. archived is included so all spec booleans share one absence rule.
func TestFetchRepositoryOmitsBooleansWhenAbsent(t *testing.T) {
	out := exportYAML(t, `{"visibility":"private"}`)
	for _, key := range []string{
		"request_access_enabled", "enforce_auth_checks_on_uploads", "archived",
		"automatic_rebase_enabled",
		"resolve_outdated_diff_discussions", "printing_merge_request_link_enabled",
		"remove_source_branch_after_merge",
		"only_allow_merge_if_pipeline_succeeds", "allow_merge_on_skipped_pipeline",
		"only_allow_merge_if_all_discussions_are_resolved",
	} {
		if strings.Contains(out, key) {
			t.Errorf("yaml contains %q, want it omitted when the API did not report it\n%s", key, out)
		}
	}
}
