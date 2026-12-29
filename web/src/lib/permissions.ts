// Mirror of server/internal/permission. The server is the source of truth and
// enforces every permission; the UI only uses them to decide what to show.
export const Permission = {
  WorkspaceRead: 'ahoy:workspace:read',
  WorkspaceWrite: 'ahoy:workspace:write',
  RoomRead: 'ahoy:room:read',
  RoomWrite: 'ahoy:room:write',
  RoomAdmin: 'ahoy:room:admin',
  MessageSend: 'ahoy:message:send',
  ContextWrite: 'ahoy:context:write',
  /** Whoever is in a server without it is a guest: they only find what they share a channel with. */
  TeamRead: 'ahoy:team:read',
  PeopleInvite: 'ahoy:people:invite',
  AdminAccess: 'ahoy:admin:access',
} as const

export type PermissionName = (typeof Permission)[keyof typeof Permission]
