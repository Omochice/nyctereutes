package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

var errProjectPathMissing = errors.New("response carries no path_with_namespace")

// Reports the full path of the project the current directory's git repository belongs to, as glab resolves it.
// An error means glab could not resolve one or GitLab did not answer with it.
func (c *Client) CurrentProjectPath(ctx context.Context) (string, error) {
	out, err := c.runner.Run(ctx, glabAPI, "projects/:fullpath")
	if err != nil {
		return "", fmt.Errorf("resolve the current project: %w", err)
	}
	var project struct {
		PathWithNamespace string `json:"path_with_namespace"`
	}
	if err := json.Unmarshal(out, &project); err != nil {
		return "", fmt.Errorf("parse the current project: %w", err)
	}
	if project.PathWithNamespace == "" {
		return "", fmt.Errorf("resolve the current project: %w", errProjectPathMissing)
	}
	return project.PathWithNamespace, nil
}
