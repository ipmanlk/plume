import type { DtoCreateTaskRequest } from "../../api/types.gen";

export interface TaskCreateFormValues {
  title: string;
  description: string;
  statusId: string;
  priority: string;
  assigneeIds: string[];
  parentId?: string;
  cycleId?: string | null;
  estimate?: number | null;
  startedAt?: string;
  dueAt?: string;
}

export function buildTaskCreateRequest(
  values: TaskCreateFormValues,
): DtoCreateTaskRequest {
  const body: DtoCreateTaskRequest = {
    title: values.title.trim(),
    description: values.description,
    status_id: values.statusId,
    priority: values.priority,
    assignee_ids: values.assigneeIds,
  };
  if (values.parentId) body.parent_task_id = values.parentId;
  if (values.cycleId) body.cycle_id = values.cycleId;
  if (values.estimate != null) body.estimate = values.estimate;
  if (values.startedAt) {
    body.started_at = new Date(values.startedAt).toISOString();
  }
  if (values.dueAt) {
    body.due_at = new Date(values.dueAt).toISOString();
  }
  return body;
}
