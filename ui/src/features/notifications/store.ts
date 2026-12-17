import { signal } from "@preact/signals-core";
import {
  getNotifications,
  getNotificationsUnreadCount,
  patchNotificationsByIdRead,
  patchNotificationsReadAll,
} from "@/api";
import type { DtoNotificationResponse } from "@/api";

// State
export interface NotificationState {
  items: DtoNotificationResponse[];
  isLoading: boolean;
  hasMore: boolean;
  nextCursor: string | undefined;
  isFetchingMore: boolean;
}

const initial: NotificationState = {
  items: [],
  isLoading: false,
  hasMore: false,
  nextCursor: undefined,
  isFetchingMore: false,
};

export const notifications = signal<NotificationState>({ ...initial });
export const unreadCount = signal<number>(0);
const seenNotificationEvents = new Set<string>();
let notificationListGeneration = 0;
let firstPageEventsInFlight: DtoNotificationResponse[] | null = null;
let unreadCountRevision = 0;
let unreadCountFetchGeneration = 0;

function updateUnreadCountLocally(count: number): void {
  unreadCountRevision++;
  unreadCount.value = count;
}

function mergeFirstPageEvents(
  items: DtoNotificationResponse[],
  events: DtoNotificationResponse[],
): DtoNotificationResponse[] {
  const existingIDs = new Set(
    items.map((item) => item.id).filter((id): id is string => !!id),
  );
  const newEvents: DtoNotificationResponse[] = [];
  for (let i = events.length - 1; i >= 0; i--) {
    const event = events[i];
    if (event.id && existingIDs.has(event.id)) continue;
    if (event.id) existingIDs.add(event.id);
    newEvents.push(event);
  }
  return [...newEvents, ...items];
}

// Actions
/** Fetch the first page of notifications. */
export async function fetchNotifications(unreadOnly?: boolean): Promise<void> {
  const generation = ++notificationListGeneration;
  const events = [...(firstPageEventsInFlight ?? [])];
  firstPageEventsInFlight = events;
  notifications.value = { ...initial, isLoading: true };
  try {
    const params: Record<string, string> = { limit: "20" };
    if (unreadOnly) params.unread_only = "true";
    const { data } = await getNotifications({ query: params });
    if (generation !== notificationListGeneration) return;
    const result = data ?? { items: [], has_more: false };
    notifications.value = {
      items: mergeFirstPageEvents(result.items ?? [], events),
      isLoading: false,
      hasMore: result.has_more ?? false,
      nextCursor: result.next_cursor,
      isFetchingMore: false,
    };
  } catch {
    if (generation !== notificationListGeneration) return;
    notifications.value = {
      ...initial,
      items: mergeFirstPageEvents([], events),
    };
  } finally {
    if (firstPageEventsInFlight === events) {
      firstPageEventsInFlight = null;
    }
  }
}

/** Fetch the next page (cursor-based). */
export async function fetchMoreNotifications(
  unreadOnly?: boolean,
): Promise<void> {
  const s = notifications.value;
  if (!s.hasMore || s.isFetchingMore) return;
  const generation = notificationListGeneration;
  notifications.value = { ...s, isFetchingMore: true };
  try {
    const params: Record<string, string> = { limit: "20" };
    if (s.nextCursor) params.cursor = s.nextCursor;
    if (unreadOnly) params.unread_only = "true";
    const { data } = await getNotifications({ query: params });
    if (generation !== notificationListGeneration) return;
    const result = data ?? { items: [], has_more: false };
    const current = notifications.value;
    const existingIDs = new Set(
      current.items.map((item) => item.id).filter((id): id is string => !!id),
    );
    const newItems = (result.items ?? []).filter((item) => {
      if (!item.id) return true;
      if (existingIDs.has(item.id)) return false;
      existingIDs.add(item.id);
      return true;
    });
    notifications.value = {
      ...current,
      items: [...current.items, ...newItems],
      isLoading: false,
      hasMore: result.has_more ?? false,
      nextCursor: result.next_cursor,
      isFetchingMore: false,
    };
  } catch {
    if (generation !== notificationListGeneration) return;
    notifications.value = {
      ...notifications.value,
      isFetchingMore: false,
    };
  }
}

/** Mark a single notification as read. */
export async function markNotificationRead(id: string): Promise<void> {
  try {
    await patchNotificationsByIdRead({ path: { id } });
  } catch {
    /* optimistically proceed */
  }
  const s = notifications.value;
  const wasUnread = s.items.some((n) => n.id === id && !n.is_read);
  notifications.value = {
    ...s,
    items: s.items.map((n) => (n.id === id ? { ...n, is_read: true } : n)),
  };
  if (wasUnread) {
    updateUnreadCountLocally(Math.max(0, unreadCount.value - 1));
  }
}

/** Mark all notifications as read. */
export async function markAllNotificationsRead(): Promise<void> {
  try {
    await patchNotificationsReadAll();
  } catch {
    /* optimistically proceed */
  }
  const s = notifications.value;
  notifications.value = {
    ...s,
    items: s.items.map((n) => ({ ...n, is_read: true })),
  };
  updateUnreadCountLocally(0);
}

/** Fetch the unread count (for badge display). */
export async function fetchUnreadCount(): Promise<void> {
  const generation = ++unreadCountFetchGeneration;
  while (generation === unreadCountFetchGeneration) {
    const revision = unreadCountRevision;
    try {
      const { data } = await getNotificationsUnreadCount();
      if (generation !== unreadCountFetchGeneration) return;
      if (revision !== unreadCountRevision) continue;
      unreadCount.value = (data as { count?: number })?.count ?? 0;
      return;
    } catch {
      /* ignore */
      return;
    }
  }
}

/**
 * Apply a real-time `notification_new` WebSocket event.
 *
 * Increments the unread badge and prepends the notification to the inbox
 * list when loaded. Events received during the first-page fetch are buffered
 * and merged when that response arrives.
 */
export function handleNotificationEvent(notif: DtoNotificationResponse): void {
  const s = notifications.value;
  const alreadyInInbox =
    notif.id !== undefined && s.items.some((item) => item.id === notif.id);
  if (
    alreadyInInbox ||
    (notif.id !== undefined && seenNotificationEvents.has(notif.id))
  ) {
    return;
  }
  if (notif.id !== undefined) {
    seenNotificationEvents.add(notif.id);
  }
  firstPageEventsInFlight?.push(notif);

  // Bump the unread badge.
  if (!notif.is_read) {
    updateUnreadCountLocally(unreadCount.value + 1);
  }
  // Prepend to the inbox if it has been loaded (non-empty items or an
  // explicit empty state). Avoids inserting into a never-loaded list.
  if (s.items.length > 0 || !s.isLoading) {
    notifications.value = {
      ...s,
      items: [notif, ...s.items],
    };
  }
}
