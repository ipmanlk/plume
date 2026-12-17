package e2e

import (
	"net/http"
	"testing"
)

type viewFilters struct {
	Search     string `json:"search,omitempty"`
	Priority   string `json:"priority,omitempty"`
	StatusID   string `json:"status_id,omitempty"`
	AssigneeID string `json:"assignee_id,omitempty"`
	CycleID    string `json:"cycle_id,omitempty"`
}

type viewResponse struct {
	ID        string      `json:"id"`
	ProjectID *string     `json:"project_id,omitempty"`
	Name      string      `json:"name"`
	Layout    string      `json:"layout"`
	Filters   viewFilters `json:"filters"`
}

func TestViewLifecycle(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	cookie := loginCookie(t, app)

	// 1. Create a project
	var projectID string
	t.Run("create_project", func(t *testing.T) {
		resp := doJSON(t, http.MethodPost, app.URL("/api/projects"), map[string]string{"name": "View Test Project"}, cookie)
		var p projectResponse
		readBodyJSON(t, resp, &p)
		projectID = p.ID
	})

	// 2. Verify no views exist yet (no default views)
	t.Run("no_default_views", func(t *testing.T) {
		resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectID+"/views"), nil, cookie)
		var views []viewResponse
		readBodyJSON(t, resp, &views)
		if len(views) != 0 {
			t.Fatalf("expected 0 views, got %d", len(views))
		}
	})

	// 3. Create a custom project view
	var customViewID string
	t.Run("create_custom_view", func(t *testing.T) {
		resp := doJSON(t, http.MethodPost, app.URL("/api/views"), map[string]any{
			"project_id": projectID,
			"name":       "High Priority",
			"layout":     "list",
			"filters":    map[string]string{"priority": "high"},
		}, cookie)
		var v viewResponse
		readBodyJSON(t, resp, &v)
		customViewID = v.ID
		if v.Name != "High Priority" {
			t.Fatalf("name = %q, want High Priority", v.Name)
		}
		if v.Layout != "list" {
			t.Fatalf("layout = %q, want list", v.Layout)
		}
		if v.Filters.Priority != "high" {
			t.Fatalf("filters.priority = %q, want high", v.Filters.Priority)
		}
	})

	// 4. Update the view
	t.Run("update_view", func(t *testing.T) {
		resp := doJSON(t, http.MethodPatch, app.URL("/api/views/"+customViewID), map[string]any{
			"name":    "Urgent + High",
			"filters": map[string]string{"priority": "urgent"},
		}, cookie)
		var v viewResponse
		readBodyJSON(t, resp, &v)
		if v.Name != "Urgent + High" {
			t.Fatalf("name = %q, want Urgent + High", v.Name)
		}
		if v.Filters.Priority != "urgent" {
			t.Fatalf("filters.priority = %q, want urgent", v.Filters.Priority)
		}
	})

	// 5. Pin the view
	t.Run("pin_view", func(t *testing.T) {
		resp := doJSON(t, http.MethodPost, app.URL("/api/views/"+customViewID+"/pin"), nil, cookie)
		requireStatus(t, resp, http.StatusNoContent, "pin view")
	})

	// 6. Verify pinned views include it
	t.Run("list_pinned", func(t *testing.T) {
		resp := doJSON(t, http.MethodGet, app.URL("/api/views/pins"), nil, cookie)
		var pinned []viewResponse
		readBodyJSON(t, resp, &pinned)
		if len(pinned) < 1 {
			t.Fatalf("expected at least 1 pinned view, got %d", len(pinned))
		}
		found := false
		for _, v := range pinned {
			if v.ID == customViewID {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("custom view not found in pinned list")
		}
	})

	// 7. Unpin the view
	t.Run("unpin_view", func(t *testing.T) {
		resp := doJSON(t, http.MethodDelete, app.URL("/api/views/"+customViewID+"/pin"), nil, cookie)
		requireStatus(t, resp, http.StatusNoContent, "unpin view")
	})

	// 8. Delete the view
	t.Run("delete_custom_view", func(t *testing.T) {
		resp := doJSON(t, http.MethodDelete, app.URL("/api/views/"+customViewID), nil, cookie)
		requireStatus(t, resp, http.StatusNoContent, "delete view")
	})

	// 9. Verify 404 after delete
	t.Run("get_deleted_view_returns_404", func(t *testing.T) {
		resp := doJSON(t, http.MethodGet, app.URL("/api/views/"+customViewID), nil, cookie)
		requireStatus(t, resp, http.StatusNotFound, "get deleted view")
	})
}

func TestViewProjectScopeRequiresAccess(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	adminCookie := loginCookie(t, app)
	projectID := createProject(t, app, adminCookie)

	// Invite a viewer and add them to the project so they can create a view.
	viewerID, viewerCookie := inviteUserE2E(t, app, adminCookie, "Vera Viewer", "vera-view@test.com", "viewer")
	addResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectID+"/members"), map[string]any{
		"user_id": viewerID,
		"role":    "viewer",
	}, adminCookie)
	requireStatus(t, addResp, http.StatusCreated, "add viewer to project")
	addResp.Body.Close()

	createResp := doJSON(t, http.MethodPost, app.URL("/api/views"), map[string]any{
		"project_id": projectID,
		"name":       "Viewer Private View",
		"layout":     "list",
	}, viewerCookie)
	requireStatus(t, createResp, http.StatusCreated, "viewer creates project view")
	var view viewResponse
	readBodyJSON(t, createResp, &view)

	pinResp := doJSON(t, http.MethodPost, app.URL("/api/views/"+view.ID+"/pin"), nil, viewerCookie)
	requireStatus(t, pinResp, http.StatusNoContent, "viewer pins accessible view")
	pinResp.Body.Close()

	// Removing the viewer from the project must revoke access to its views.
	removeResp := doJSON(t, http.MethodDelete, app.URL("/api/projects/"+projectID+"/members/"+viewerID), nil, adminCookie)
	requireStatus(t, removeResp, http.StatusNoContent, "remove viewer from project")
	removeResp.Body.Close()

	resp := doJSON(t, http.MethodGet, app.URL("/api/views/"+view.ID), nil, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("viewer GET project view after removal status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = doJSON(t, http.MethodPatch, app.URL("/api/views/"+view.ID), map[string]any{"name": "Stolen Name"}, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("viewer PATCH project view after removal status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = doJSON(t, http.MethodDelete, app.URL("/api/views/"+view.ID), nil, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("viewer DELETE project view after removal status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = doJSON(t, http.MethodGet, app.URL("/api/views/pins"), nil, viewerCookie)
	requireStatus(t, resp, http.StatusOK, "viewer list pinned after removal")
	var pinned []viewResponse
	readBodyJSON(t, resp, &pinned)
	for _, p := range pinned {
		if p.ID == view.ID {
			t.Fatalf("pinned views leaked project view %q after project access was removed", p.ID)
		}
	}

	// A project view created by an admin in the same project is also inaccessible
	// to the removed viewer, and cannot be pinned.
	adminCreate := doJSON(t, http.MethodPost, app.URL("/api/views"), map[string]any{
		"project_id": projectID,
		"name":       "Admin Project View",
		"layout":     "board",
	}, adminCookie)
	requireStatus(t, adminCreate, http.StatusCreated, "admin creates project view")
	var adminView viewResponse
	readBodyJSON(t, adminCreate, &adminView)

	resp = doJSON(t, http.MethodGet, app.URL("/api/views/"+adminView.ID), nil, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed viewer GET admin project view status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = doJSON(t, http.MethodPost, app.URL("/api/views/"+adminView.ID+"/pin"), nil, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed viewer PIN admin project view status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()
}
