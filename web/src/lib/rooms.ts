export const roomKeys = {
  lists: ['rooms', 'list'] as const,
  list: (joined: boolean) => ['rooms', 'list', { joined }] as const,
  detail: (id: string) => ['rooms', 'detail', id] as const,
  members: (id: string) => ['rooms', 'detail', id, 'members'] as const,
}
