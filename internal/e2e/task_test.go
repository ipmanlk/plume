package e2e

import (
	"io"
	"net/http"
	"testing"
)

func TestTaskCRUD(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	cookie := loginCookie(t, app)

	// Create project first.
	resp := doJSON(t, http.MethodPost, app.URL("/api/projects"), map[string]string{"name": "Tasks Project"}, cookie)
	var project projectResponse
	readBodyJSON(t, resp, &project)

	// Get a status ID for task creation.
	resp = doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/statuses"), nil, cookie)
	var statuses []taskStatusResponse
	readBodyJSON(t, resp, &statuses)
	if len(statuses) == 0 {
		t.Fatal("expected default statuses")
	}
	statusID := statuses[0].ID

	var taskID string

	t.Run("create", func(t *testing.T) {
		resp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+project.ID+"/tasks"), map[string]string{
			"title": "First task", "status_id": statusID,
		}, cookie)
		var task taskResponse
		readBodyJSON(t, resp, &task)
		if task.Title != "First task" {
			t.Fatalf("title = %q, want First task", task.Title)
		}
		taskID = task.ID
	})

	t.Run("list", func(t *testing.T) {
		resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/tasks"), nil, cookie)
		var tasks []taskResponse
		readBodyJSON(t, resp, &tasks)
		if len(tasks) == 0 {
			t.Fatal("expected at least 1 task")
		}
	})

	t.Run("update", func(t *testing.T) {
		resp := doJSON(t, http.MethodPut, app.URL("/api/projects/"+project.ID+"/tasks/"+taskID), map[string]string{
			"title": "Updated task",
		}, cookie)
		var task taskResponse
		readBodyJSON(t, resp, &task)
		if task.Title != "Updated task" {
			t.Fatalf("title = %q, want Updated task", task.Title)
		}
	})

	t.Run("get_by_id", func(t *testing.T) {
		resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/tasks/"+taskID), nil, cookie)
		var task taskResponse
		readBodyJSON(t, resp, &task)
		if task.Title != "Updated task" {
			t.Fatalf("title = %q, want Updated task", task.Title)
		}
	})

	t.Run("delete", func(t *testing.T) {
		resp := doJSON(t, http.MethodDelete, app.URL("/api/projects/"+project.ID+"/tasks/"+taskID), nil, cookie)
		resp.Body.Close()
		requireStatus(t, resp, http.StatusNoContent, "delete task")
	})

	t.Run("list_after_delete", func(t *testing.T) {
		resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/tasks"), nil, cookie)
		var tasks []taskResponse
		readBodyJSON(t, resp, &tasks)
		if len(tasks) != 0 {
			t.Fatalf("expected 0 tasks after delete, got %d", len(tasks))
		}
	})
}

func TestTaskMove(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	cookie := loginCookie(t, app)

	// Create project and get two statuses.
	resp := doJSON(t, http.MethodPost, app.URL("/api/projects"), map[string]string{"name": "Move Project"}, cookie)
	var project projectResponse
	readBodyJSON(t, resp, &project)

	resp = doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/statuses"), nil, cookie)
	var statuses []taskStatusResponse
	readBodyJSON(t, resp, &statuses)
	if len(statuses) < 2 {
		t.Fatal("expected at least 2 statuses")
	}
	statusID1, statusID2 := statuses[0].ID, statuses[1].ID

	// Create a task in status 1.
	resp = doJSON(t, http.MethodPost, app.URL("/api/projects/"+project.ID+"/tasks"), map[string]string{
		"title": "Movable", "status_id": statusID1,
	}, cookie)
	var task taskResponse
	readBodyJSON(t, resp, &task)

	// Move it to status 2.
	resp = doJSON(t, http.MethodPatch, app.URL("/api/projects/"+project.ID+"/tasks/"+task.ID+"/position"), map[string]string{
		"status_id": statusID2, "position_key": "b0",
	}, cookie)
	var moved taskResponse
	readBodyJSON(t, resp, &moved)
	if moved.StatusID != statusID2 {
		t.Fatalf("status_id after move = %q, want %q", moved.StatusID, statusID2)
	}

	// Verify via GET.
	resp = doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/tasks/"+task.ID), nil, cookie)
	var single taskResponse
	readBodyJSON(t, resp, &single)
	if single.StatusID != statusID2 {
		t.Fatalf("fetched status_id = %q, want %q", single.StatusID, statusID2)
	}
}

func TestTaskMoveRequiresCreatePermissionInTargetProject(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	adminCookie := loginCookie(t, app)

	createProjectWithSlug := func(name, slug string) projectResponse {
		t.Helper()
		resp := doJSON(t, http.MethodPost, app.URL("/api/projects"), map[string]string{
			"name": name,
			"slug": slug,
		}, adminCookie)
		requireStatus(t, resp, http.StatusCreated, "create "+name)
		var project projectResponse
		readBodyJSON(t, resp, &project)
		resp.Body.Close()
		return project
	}

	source := createProjectWithSlug("Source", "move-source")
	target := createProjectWithSlug("Target", "move-target")

	getDefaultStatus := func(projectID string) string {
		t.Helper()
		resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectID+"/statuses"), nil, adminCookie)
		requireStatus(t, resp, http.StatusOK, "list project statuses")
		var statuses []taskStatusResponse
		readBodyJSON(t, resp, &statuses)
		resp.Body.Close()
		if len(statuses) == 0 {
			t.Fatal("expected project to have a default status")
		}
		return statuses[0].ID
	}
	sourceStatusID := getDefaultStatus(source.ID)
	targetStatusID := getDefaultStatus(target.ID)

	resp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+source.ID+"/tasks"), map[string]string{
		"title":     "Restricted move",
		"status_id": sourceStatusID,
	}, adminCookie)
	requireStatus(t, resp, http.StatusCreated, "create source task")
	var task taskResponse
	readBodyJSON(t, resp, &task)
	resp.Body.Close()

	inviteResp := doJSON(t, http.MethodPost, app.URL("/api/invites"), map[string]string{"role": "viewer"}, adminCookie)
	requireStatus(t, inviteResp, http.StatusCreated, "invite viewer")
	var invite struct {
		Token string `json:"token"`
	}
	readBodyJSON(t, inviteResp, &invite)
	inviteResp.Body.Close()

	acceptResp := doJSON(t, http.MethodPost, app.URL("/api/invites/"+invite.Token+"/accept"), map[string]any{
		"name": "Vera Viewer", "email": "move-viewer@test.com", "password": "password123",
	}, "")
	requireStatus(t, acceptResp, http.StatusCreated, "accept viewer invite")
	acceptResp.Body.Close()
	viewerCookie := loginAs(t, app, "move-viewer@test.com", "password123")

	usersResp := doJSON(t, http.MethodGet, app.URL("/api/users"), nil, adminCookie)
	requireStatus(t, usersResp, http.StatusOK, "list users")
	var usersPage struct {
		Items []userResponse `json:"items"`
	}
	readBodyJSON(t, usersResp, &usersPage)
	usersResp.Body.Close()
	var viewerID string
	for _, user := range usersPage.Items {
		if user.Email == "move-viewer@test.com" {
			viewerID = user.ID
			break
		}
	}
	if viewerID == "" {
		t.Fatal("could not resolve viewer user id")
	}

	for _, membership := range []struct {
		projectID string
		role      string
	}{
		{projectID: source.ID, role: "admin"},
		{projectID: target.ID, role: "viewer"},
	} {
		memberResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+membership.projectID+"/members"), map[string]string{
			"user_id": viewerID,
			"role":    membership.role,
		}, adminCookie)
		requireStatus(t, memberResp, http.StatusCreated, "add viewer to project")
		memberResp.Body.Close()
	}

	// The viewer can edit the source project, but target-project viewer access
	// does not grant task:create. Moving a task into that project must be denied.
	moveResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+source.ID+"/tasks/"+task.ID+"/move"), map[string]string{
		"to_project_id": target.ID,
		"to_status_id":  targetStatusID,
	}, viewerCookie)
	defer moveResp.Body.Close()
	requireStatus(t, moveResp, http.StatusForbidden, "move task into project without task:create")

	// The denied operation must leave the task in its source project.
	sourceTaskResp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+source.ID+"/tasks/"+task.ID), nil, adminCookie)
	defer sourceTaskResp.Body.Close()
	requireStatus(t, sourceTaskResp, http.StatusOK, "verify source task remains")

	promoteResp := doJSON(t, http.MethodPut, app.URL("/api/projects/"+target.ID+"/members/"+viewerID), map[string]string{
		"role": "admin",
	}, adminCookie)
	requireStatus(t, promoteResp, http.StatusOK, "grant target task:create permission")
	promoteResp.Body.Close()

	moveResp = doJSON(t, http.MethodPost, app.URL("/api/projects/"+source.ID+"/tasks/"+task.ID+"/move"), map[string]string{
		"to_project_id": target.ID,
		"to_status_id":  targetStatusID,
	}, viewerCookie)
	requireStatus(t, moveResp, http.StatusOK, "move task with target task:create permission")
	var movedTask struct {
		ProjectID string `json:"project_id"`
	}
	readBodyJSON(t, moveResp, &movedTask)
	if movedTask.ProjectID != target.ID {
		t.Errorf("moved task project_id = %q, want %q", movedTask.ProjectID, target.ID)
	}
}

func TestTaskMoveRejectsArchivedTargetProject(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	cookie := loginCookie(t, app)

	sourceID := createProject(t, app, cookie)
	targetResp := doJSON(t, http.MethodPost, app.URL("/api/projects"), map[string]string{
		"name": "Archived target",
		"slug": "archived-target",
	}, cookie)
	requireStatus(t, targetResp, http.StatusCreated, "create target project")
	var target projectResponse
	readBodyJSON(t, targetResp, &target)
	targetResp.Body.Close()

	getDefaultStatus := func(projectID string) string {
		t.Helper()
		resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectID+"/statuses"), nil, cookie)
		requireStatus(t, resp, http.StatusOK, "list project statuses")
		var statuses []taskStatusResponse
		readBodyJSON(t, resp, &statuses)
		resp.Body.Close()
		if len(statuses) == 0 {
			t.Fatal("expected project to have a default status")
		}
		return statuses[0].ID
	}
	sourceStatusID := getDefaultStatus(sourceID)
	targetStatusID := getDefaultStatus(target.ID)

	taskResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+sourceID+"/tasks"), map[string]string{
		"title":     "Keep out of archived project",
		"status_id": sourceStatusID,
	}, cookie)
	requireStatus(t, taskResp, http.StatusCreated, "create source task")
	var task taskResponse
	readBodyJSON(t, taskResp, &task)
	taskResp.Body.Close()

	archiveResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+target.ID+"/archive"), nil, cookie)
	requireStatus(t, archiveResp, http.StatusNoContent, "archive target project")
	archiveResp.Body.Close()

	moveResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+sourceID+"/tasks/"+task.ID+"/move"), map[string]string{
		"to_project_id": target.ID,
		"to_status_id":  targetStatusID,
	}, cookie)
	defer moveResp.Body.Close()
	requireStatus(t, moveResp, http.StatusConflict, "move task into archived project")
	var moveError struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	readBodyJSON(t, moveResp, &moveError)
	if moveError.Error.Code != "project_archived" {
		t.Errorf("move error code = %q, want project_archived", moveError.Error.Code)
	}

	sourceTaskResp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+sourceID+"/tasks/"+task.ID), nil, cookie)
	defer sourceTaskResp.Body.Close()
	requireStatus(t, sourceTaskResp, http.StatusOK, "verify task remains in source project")
}

// TestTaskBatchUpdate_StatusChange exercises the BatchUpdate endpoint with a
// status change across multiple tasks. This path runs the mutation loop
// inside RunInTransaction, which calls repo.Update / GeneratePositionKey /
// SetAssignees: each of which must reuse the outer transaction rather than
// starting a nested one (would deadlock under SetMaxOpenConns(1)).
//
// Regression guard for BatchUpdate atomicity and the nested-tx fix.
func TestTaskBatchUpdate_StatusChange(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	cookie := loginCookie(t, app)

	// Create project + fetch statuses.
	resp := doJSON(t, http.MethodPost, app.URL("/api/projects"), map[string]string{"name": "Batch Project"}, cookie)
	var project projectResponse
	readBodyJSON(t, resp, &project)

	resp = doJSON(t, http.MethodGet, app.URL("/api/projects/"+project.ID+"/statuses"), nil, cookie)
	var statuses []taskStatusResponse
	readBodyJSON(t, resp, &statuses)
	if len(statuses) < 2 {
		t.Fatalf("expected >=2 statuses, got %d", len(statuses))
	}
	srcStatus := statuses[0].ID
	dstStatus := statuses[1].ID

	// Create 3 tasks in the source status.
	var taskIDs []string
	for i := 0; i < 3; i++ {
		resp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+project.ID+"/tasks"), map[string]string{
			"title": "Batch task", "status_id": srcStatus,
		}, cookie)
		var task taskResponse
		readBodyJSON(t, resp, &task)
		taskIDs = append(taskIDs, task.ID)
	}

	// Batch-update all 3 to the destination status. This must not deadlock.
	resp = doJSON(t, http.MethodPost, app.URL("/api/projects/"+project.ID+"/tasks/batch"), map[string]any{
		"task_ids":  taskIDs,
		"status_id": dstStatus,
	}, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("batch update status = %d, want 200 (deadlock or error)", resp.StatusCode)
	}
	var updated []taskResponse
	readBodyJSON(t, resp, &updated)
	if len(updated) != 3 {
		t.Fatalf("expected 3 updated tasks, got %d", len(updated))
	}
	for _, u := range updated {
		if u.StatusID != dstStatus {
			t.Fatalf("task %s status = %q, want %q", u.ID, u.StatusID, dstStatus)
		}
	}
}

func TestTaskReadersCanViewActivityAndSubtasks(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	adminCookie := loginCookie(t, app)

	projectID := createProject(t, app, adminCookie)
	resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectID+"/statuses"), nil, adminCookie)
	requireStatus(t, resp, http.StatusOK, "list statuses")
	var statuses []taskStatusResponse
	readBodyJSON(t, resp, &statuses)
	resp.Body.Close()
	statusID := statuses[0].ID

	parentResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectID+"/tasks"), map[string]string{
		"title": "Parent task", "status_id": statusID,
	}, adminCookie)
	requireStatus(t, parentResp, http.StatusCreated, "create parent task")
	var parent taskResponse
	readBodyJSON(t, parentResp, &parent)
	parentResp.Body.Close()

	childResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectID+"/tasks"), map[string]string{
		"title": "Child task", "status_id": statusID, "parent_task_id": parent.ID,
	}, adminCookie)
	requireStatus(t, childResp, http.StatusCreated, "create child task")
	childResp.Body.Close()

	viewerID, viewerCookie := inviteUserE2E(t, app, adminCookie, "Vera Viewer", "task-viewer@test.com", "viewer")
	addResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectID+"/members"), map[string]any{
		"user_id": viewerID, "role": "viewer",
	}, adminCookie)
	requireStatus(t, addResp, http.StatusCreated, "add viewer to project")
	addResp.Body.Close()

	// Viewers have task:view and must be able to read the task's activity and
	// subtasks, not just its core fields.
	for _, path := range []string{
		"/api/projects/" + projectID + "/tasks/" + parent.ID,
		"/api/projects/" + projectID + "/tasks/" + parent.ID + "/activity",
		"/api/projects/" + projectID + "/tasks/" + parent.ID + "/subtasks",
	} {
		readResp := doJSON(t, http.MethodGet, app.URL(path), nil, viewerCookie)
		requireStatus(t, readResp, http.StatusOK, "viewer GET "+path)
		readResp.Body.Close()
	}

	// Task reads must remain available in archived projects.
	archiveResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectID+"/archive"), nil, adminCookie)
	requireStatus(t, archiveResp, http.StatusNoContent, "archive project")
	archiveResp.Body.Close()
	for _, path := range []string{
		"/api/projects/" + projectID + "/tasks/" + parent.ID + "/activity",
		"/api/projects/" + projectID + "/tasks/" + parent.ID + "/subtasks",
	} {
		readResp := doJSON(t, http.MethodGet, app.URL(path), nil, viewerCookie)
		requireStatus(t, readResp, http.StatusOK, "viewer GET archived "+path)
		readResp.Body.Close()
	}
}

func TestTaskCustomFieldValuesErrorStatus(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	adminCookie := loginCookie(t, app)

	projectA := createProject(t, app, adminCookie)
	statusResp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectA+"/statuses"), nil, adminCookie)
	requireStatus(t, statusResp, http.StatusOK, "list statuses")
	var statuses []taskStatusResponse
	readBodyJSON(t, statusResp, &statuses)
	statusResp.Body.Close()

	taskResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectA+"/tasks"), map[string]string{
		"title": "Private task", "status_id": statuses[0].ID,
	}, adminCookie)
	requireStatus(t, taskResp, http.StatusCreated, "create private task")
	var task taskResponse
	readBodyJSON(t, taskResp, &task)
	taskResp.Body.Close()

	projectB := createProject(t, app, adminCookie)
	viewerID, viewerCookie := inviteUserE2E(t, app, adminCookie, "Vera Viewer", "field-viewer@test.com", "viewer")
	addResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectB+"/members"), map[string]any{
		"user_id": viewerID, "role": "viewer",
	}, adminCookie)
	requireStatus(t, addResp, http.StatusCreated, "add viewer to project B")
	addResp.Body.Close()

	// A viewer with access to project B must not be able to read values for a
	// task in project A, and the denial must not be reported as a 500.
	resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectB+"/tasks/"+task.ID+"/custom-fields"), nil, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("forbidden task custom fields status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()

	// Missing or inaccessible tasks must not be reported as a 500.
	resp = doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectB+"/tasks/missing-task/custom-fields"), nil, viewerCookie)
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing task custom fields status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestTaskLabelsErrorStatus(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	adminCookie := loginCookie(t, app)

	projectA := createProject(t, app, adminCookie)
	statusResp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectA+"/statuses"), nil, adminCookie)
	requireStatus(t, statusResp, http.StatusOK, "list statuses")
	var statuses []taskStatusResponse
	readBodyJSON(t, statusResp, &statuses)
	statusResp.Body.Close()

	taskResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectA+"/tasks"), map[string]string{
		"title": "Private task", "status_id": statuses[0].ID,
	}, adminCookie)
	requireStatus(t, taskResp, http.StatusCreated, "create private task")
	var task taskResponse
	readBodyJSON(t, taskResp, &task)
	taskResp.Body.Close()

	projectB := createProject(t, app, adminCookie)
	viewerID, viewerCookie := inviteUserE2E(t, app, adminCookie, "Vera Viewer", "label-viewer@test.com", "viewer")
	addResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectB+"/members"), map[string]any{
		"user_id": viewerID, "role": "viewer",
	}, adminCookie)
	requireStatus(t, addResp, http.StatusCreated, "add viewer to project B")
	addResp.Body.Close()

	// A viewer with access to project B must not be able to read labels for a
	// task in project A, and the denial must map to 403/404, not 500.
	resp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectB+"/tasks/"+task.ID+"/labels"), nil, viewerCookie)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("forbidden task labels status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()

	// Missing tasks must map to 403/404, not 500.
	resp = doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectB+"/tasks/missing-task/labels"), nil, viewerCookie)
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing task labels status = %d, want 403/404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestTaskDeleteRequiresTaskInURLProject(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	adminCookie := loginCookie(t, app)

	projectA := createProject(t, app, adminCookie)
	projectB := createProject(t, app, adminCookie)
	statusResp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectB+"/statuses"), nil, adminCookie)
	requireStatus(t, statusResp, http.StatusOK, "list statuses")
	var statuses []taskStatusResponse
	readBodyJSON(t, statusResp, &statuses)
	statusResp.Body.Close()

	parentResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectB+"/tasks"), map[string]string{
		"title": "Parent B", "status_id": statuses[0].ID,
	}, adminCookie)
	requireStatus(t, parentResp, http.StatusCreated, "create parent task")
	var parent taskResponse
	readBodyJSON(t, parentResp, &parent)
	parentResp.Body.Close()

	childResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectB+"/tasks"), map[string]string{
		"title": "Child B", "status_id": statuses[0].ID, "parent_task_id": parent.ID,
	}, adminCookie)
	requireStatus(t, childResp, http.StatusCreated, "create child task")
	var child taskResponse
	readBodyJSON(t, childResp, &child)
	childResp.Body.Close()

	// A project-scoped admin on project A only must not be able to mutate a
	// task in project B by binding project A in the URL.
	userID, userCookie := inviteUserE2E(t, app, adminCookie, "Pat Admin", "proj-admin@test.com", "viewer")
	addResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+projectA+"/members"), map[string]any{
		"user_id": userID, "role": "admin",
	}, adminCookie)
	requireStatus(t, addResp, http.StatusCreated, "add project admin to project A")
	addResp.Body.Close()

	resp := doJSON(t, http.MethodDelete, app.URL("/api/projects/"+projectA+"/tasks/"+parent.ID+"?mode=cascade"), nil, userCookie)
	requireStatus(t, resp, http.StatusNotFound, "reject cross-project task deletion")
	resp.Body.Close()

	// The parent and its child must still exist in project B.
	for _, id := range []string{parent.ID, child.ID} {
		check := doJSON(t, http.MethodGet, app.URL("/api/projects/"+projectB+"/tasks/"+id), nil, adminCookie)
		requireStatus(t, check, http.StatusOK, "task still exists "+id)
		check.Body.Close()
	}
}

func TestTaskChildListsRejectURLProjectMismatch(t *testing.T) {
	app := newE2EApp(t)
	setupOrg(t, app)
	cookie := loginCookie(t, app)

	urlProjectID := createProject(t, app, cookie)
	taskProjectID := createProject(t, app, cookie)
	statusResp := doJSON(t, http.MethodGet, app.URL("/api/projects/"+taskProjectID+"/statuses"), nil, cookie)
	requireStatus(t, statusResp, http.StatusOK, "list task project statuses")
	var statuses []taskStatusResponse
	readBodyJSON(t, statusResp, &statuses)
	statusResp.Body.Close()

	taskResp := doJSON(t, http.MethodPost, app.URL("/api/projects/"+taskProjectID+"/tasks"), map[string]string{
		"title": "Task in another project", "status_id": statuses[0].ID,
	}, cookie)
	requireStatus(t, taskResp, http.StatusCreated, "create task in another project")
	var task taskResponse
	readBodyJSON(t, taskResp, &task)
	taskResp.Body.Close()

	paths := []string{
		"/api/projects/" + urlProjectID + "/tasks/" + task.ID + "/comments",
		"/api/projects/" + urlProjectID + "/tasks/" + task.ID + "/time-entries",
		"/api/projects/" + urlProjectID + "/tasks/" + task.ID + "/attachments",
	}
	for _, path := range paths {
		resp := doJSON(t, http.MethodGet, app.URL(path), nil, cookie)
		if resp.StatusCode != http.StatusNotFound {
			b, _ := io.ReadAll(resp.Body)
			t.Errorf("GET %s: status = %d, want %d; body=%s", path, resp.StatusCode, http.StatusNotFound, b)
		}
		resp.Body.Close()
	}
}
