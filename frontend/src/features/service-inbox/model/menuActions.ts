import { inboxKey, noticeKey, type Notice } from '@/entities/user';

export type Command = 'reply' | 'select' | 'copy' | 'forward' | 'delete';
export const reactions = [
  '❤️',
  '❤️‍🔥',
  '👎',
  '🥱',
  '👌',
  '😭',
  '💘',
  '👍',
  '🔥',
  '👏',
  '😁',
  '😢',
  '🤔',
  '🎉',
] as const;
export type NoticeAction =
  | { type: 'pin'; key: string }
  | { type: 'react'; key: string; emoji: string }
  | { type: 'delete'; keys: string[] }
  | { type: 'read' | 'unread' };

export function changeNotices(rows: Notice[], action: NoticeAction): Notice[] {
  const last = rows.findLast((n) => !n.hidden);
  return rows.map((n) => {
    if (n.hidden) return n;
    const key = noticeKey(n);
    switch (action.type) {
      case 'read':
        return n.read ? n : { ...n, read: true };
      case 'unread':
        return n === last ? { ...n, read: false } : n;
      case 'pin':
        return key === action.key
          ? { ...n, pinned: !n.pinned }
          : n.pinned
            ? { ...n, pinned: false }
            : n;
      case 'react':
        return key === action.key
          ? { ...n, reaction: n.reaction === action.emoji ? undefined : action.emoji }
          : n;
      case 'delete':
        return action.keys.includes(key)
          ? { ...n, hidden: true, read: true, pinned: false, reaction: undefined }
          : n;
    }
  });
}

export interface ServicePrefs {
  pinned: boolean;
  archived: boolean;
  muted: boolean;
}
export const prefsKey = (owner: string) => inboxKey(owner) + '.prefs';
export function readPrefs(owner: string): ServicePrefs {
  let saved: Partial<ServicePrefs> | null = null;
  try {
    saved = JSON.parse(localStorage.getItem(prefsKey(owner)) ?? 'null');
  } catch {
    /* Используем настройки по умолчанию. */
  }
  return {
    archived: saved?.archived === true,
    pinned: !saved?.archived && saved?.pinned === true,
    muted: saved?.muted === true,
  };
}
