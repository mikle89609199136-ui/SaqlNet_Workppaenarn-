import type { components } from '@/types/api.generated';

export type LoginSession = components['schemas']['AuthSession'];
interface AnnouncementText {
  title: string;
  body: string;
}
export type Notice = { hidden?: boolean; pinned?: boolean; reaction?: string } & (
  | {
      kind: 'announcement';
      id: string;
      at: number;
      read: boolean;
      ru: AnnouncementText;
      en?: AnnouncementText;
    }
  | { kind: 'welcome' | 'password' | 'login' | 'ownLogin'; at: number; read: boolean }
  | { kind: 'update'; at: number; read: boolean; build: string; version: string }
);

export const inboxKey = (owner: string) => 'craneapp.service.v1.' + owner;

function valid(value: Notice) {
  return (
    value &&
    Number.isSafeInteger(value.at) &&
    value.at > 0 &&
    value.at < 8640000000000000 &&
    typeof value.read === 'boolean' &&
    (value.hidden === undefined || typeof value.hidden === 'boolean') &&
    (value.pinned === undefined || typeof value.pinned === 'boolean') &&
    (value.reaction === undefined || typeof value.reaction === 'string') &&
    ((value.kind === 'announcement' &&
      typeof value.id === 'string' &&
      typeof value.ru?.title === 'string' &&
      typeof value.ru?.body === 'string' &&
      (!value.en || (typeof value.en.title === 'string' && typeof value.en.body === 'string'))) ||
      ['welcome', 'login', 'ownLogin', 'password'].includes(value.kind) ||
      (value.kind === 'update' &&
        typeof value.build === 'string' &&
        typeof value.version === 'string'))
  );
}

// Для входа сохраняем только время события. Данные устройств берём
// из активных сеансов, не записываем IP, названия устройств и id сессий на диск.
export function readInbox(owner: string): Notice[] {
  try {
    const saved = JSON.parse(localStorage.getItem(inboxKey(owner)) ?? 'null');
    if (Array.isArray(saved) && saved.every(valid) && saved.some((n) => n.kind === 'welcome'))
      return saved;
  } catch {
    /* Хранилище может быть отключено. */
  }
  return [{ kind: 'welcome', at: Date.now(), read: false }];
}

export function saveInbox(owner: string, rows: Notice[]) {
  try {
    localStorage.setItem(inboxKey(owner), JSON.stringify(rows));
  } catch {
    /* В этом случае остаётся состояние открытой вкладки. */
  }
}

export function addNotices(rows: Notice[], incoming: Notice[]) {
  // A session can stop being current without a new login. Only reconcile
  // unambiguous timestamps. Two active sessions can share a millisecond.
  const roles = new Map<number, 'login' | 'ownLogin' | null>();
  for (const item of incoming) {
    if (item.kind !== 'login' && item.kind !== 'ownLogin') continue;
    roles.set(item.at, roles.has(item.at) ? null : item.kind);
  }
  const keys = new Set<string>();
  const next: Notice[] = [];
  for (const row of rows) {
    const role = (row.kind === 'login' || row.kind === 'ownLogin') && roles.get(row.at);
    const item = role && role !== row.kind ? { ...row, kind: role } : row;
    const key = noticeKey(item);
    if (keys.has(key)) continue;
    keys.add(key);
    next.push(item);
  }
  for (const item of incoming) {
    if (!valid(item) || keys.has(noticeKey(item))) continue;
    keys.add(noticeKey(item));
    next.push(item);
  }
  if (next.length === rows.length && next.every((item, i) => item === rows[i])) return rows;
  next.sort((a, b) => Number(b.kind === 'welcome') - Number(a.kind === 'welcome') || a.at - b.at);
  // The provider polls the current build with a fresh timestamp. Keep one
  // hidden marker after eviction so it cannot reappear as an unread update.
  const latestUpdate = next.findLast((item) => item.kind === 'update');
  const kept = next.filter(
    (item, index) => item.kind === 'welcome' || item.pinned || index >= next.length - 50
  );
  if (latestUpdate && !kept.includes(latestUpdate)) {
    kept.splice(
      1,
      0,
      latestUpdate.hidden ? latestUpdate : { ...latestUpdate, hidden: true, read: true }
    );
  }
  return kept.length === rows.length && kept.every((item, i) => item === rows[i]) ? rows : kept;
}

export function noticeKey(item: Notice) {
  if (item.kind === 'announcement') return 'announcement:' + item.id;
  return item.kind === 'update' ? 'update:' + item.build : item.kind + ':' + item.at;
}

export function loginNotices(sessions: LoginSession[]): Notice[] {
  const notices: Notice[] = sessions
    .filter((s) => typeof s.isCurrent === 'boolean' && Number.isFinite(Date.parse(s.createdAt)))
    .map((s) => ({
      kind: s.isCurrent ? 'ownLogin' : 'login',
      at: Date.parse(s.createdAt),
      read: false,
    }));
  // Сервер возвращает время входа даже после быстрого выхода. В карточку
  // активного сеанса данные попадают только из самого списка устройств.
  const current = sessions.find((s) => s.isCurrent === true);
  if (!current || !Array.isArray(current.recentLoginTimesMs)) return notices;
  const since = Date.parse(current.createdAt);
  const seen = new Set(notices.filter((n) => n.kind === 'login').map((n) => n.at));
  for (const at of current.recentLoginTimesMs.slice(0, 50)) {
    if (!Number.isSafeInteger(at) || !(at >= since) || at >= 8640000000000000 || seen.has(at))
      continue;
    seen.add(at);
    notices.push({ kind: 'login', at, read: false });
  }
  return notices;
}

// Для старых уведомлений доступно только время. Если совпадение неоднозначно,
// нельзя предлагать завершить конкретный сеанс.
export function matchLogin(item: Notice, sessions: LoginSession[] | undefined) {
  if (item.kind !== 'login' && item.kind !== 'ownLogin') return;
  const matches = sessions?.filter((s) => Date.parse(s.createdAt) === item.at);
  if (matches?.length !== 1 || matches[0].isCurrent !== (item.kind === 'ownLogin')) return;
  return matches[0];
}

export function recordPasswordChange(owner: string) {
  saveInbox(
    owner,
    addNotices(readInbox(owner), [{ kind: 'password', at: Date.now(), read: false }])
  );
}
