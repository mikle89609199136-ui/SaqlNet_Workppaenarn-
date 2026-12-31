import { afterEach, expect, it } from 'vitest';
import {
  addNotices,
  inboxKey,
  loginNotices,
  matchLogin,
  readInbox,
  recordPasswordChange,
  saveInbox,
  type LoginSession,
  type Notice,
} from './serviceInbox';

const session = {
  id: 'private-id',
  deviceName: 'Test laptop',
  deviceType: 'desktop',
  location: '',
  ipAddress: '192.0.2.1',
  userAgent: '',
  createdAt: '2026-03-19T13:00:00Z',
  lastActive: '2026-03-19T14:00:00Z',
  isCurrent: false,
} satisfies LoginSession;

afterEach(() => {
  localStorage.removeItem(inboxKey('one'));
  localStorage.removeItem(inboxKey('two'));
});

it('одно приветствие и независимые отметки прочтения', () => {
  const rows = readInbox('one');
  expect(rows).toMatchObject([{ kind: 'welcome', read: false }]);
  saveInbox(
    'one',
    rows.map((n) => ({ ...n, read: true }))
  );
  expect(readInbox('one')).toMatchObject([{ kind: 'welcome', read: true }]);
  expect(readInbox('two')).toMatchObject([{ kind: 'welcome', read: false }]);
});

it('текущий и сторонний входы различаются, повторный опрос не дублирует вход', () => {
  const events = loginNotices([
    session,
    { ...session, isCurrent: true, createdAt: '2026-03-10T12:00:00Z' },
  ]);
  expect(events.map((n) => n.kind)).toEqual(['login', 'ownLogin']);
  expect(matchLogin(events[0], [session])).toBe(session);
  expect(matchLogin(events[0], [session, { ...session, id: 'second' }])).toBeUndefined();
  expect(matchLogin(events[0], [{ ...session, isCurrent: true }])).toBeUndefined();
  const rows = addNotices(readInbox('one'), events);
  expect(addNotices(rows, loginNotices([{ ...session, lastActive: '2026-04-04T00:00:00Z' }]))).toBe(
    rows
  );
  saveInbox('one', rows);
  const stored = localStorage.getItem(inboxKey('one'));
  for (const field of [session.deviceName, session.ipAddress, session.id])
    expect(stored).not.toContain(field);
});

it('сохраняет короткий вход между опросами и не дублирует активный вход', () => {
  const at = Date.parse(session.createdAt);
  const current = {
    ...session,
    isCurrent: true,
    id: 'my-session',
    createdAt: new Date(at - 10000).toISOString(),
    recentLoginTimesMs: [at + 5000, at, at, at - 20000, NaN],
  };
  const notices = loginNotices([current, session]);
  expect(notices.filter((n) => n.kind === 'login').map((n) => n.at)).toEqual([at, at + 5000]);
  const rows = addNotices(readInbox('one'), notices);
  expect(addNotices(rows, loginNotices([current]))).toBe(rows);
  const ended = rows.find((n) => n.at === at + 5000)!;
  expect(ended).toEqual({ kind: 'login', at: at + 5000, read: false });
  expect(matchLogin(ended, [current, session])).toBeUndefined();
  expect(loginNotices([{ ...current, isCurrent: false }])).toHaveLength(1);
});

it('не создаёт ложные уведомления из неполных данных', () => {
  expect(
    loginNotices([
      { ...session, createdAt: '' },
      { ...session, isCurrent: undefined as never },
    ])
  ).toEqual([]);
  const rows = addNotices(readInbox('one'), loginNotices([session]));
  expect(rows.map((n) => n.kind)).toEqual(['welcome', 'login']);
  expect(matchLogin(rows[1], [])).toBeUndefined();
});

it('обновление показывается один раз на сборку, смена пароля адресована владельцу', () => {
  const update: Notice = { kind: 'update', build: 'b1', version: '1', at: 10, read: false };
  const rows = addNotices(readInbox('one'), [update, { ...update, at: 20 }]);
  expect(rows.filter((n) => n.kind === 'update')).toHaveLength(1);
  saveInbox('one', rows);
  recordPasswordChange('one');
  expect(readInbox('one').at(-1)?.kind).toBe('password');
  expect(readInbox('two')).toHaveLength(1);
});

it('при повреждённой записи и длинной истории приветствие сохраняется', () => {
  localStorage.setItem(inboxKey('one'), 'bad-json');
  const logins = Array.from({ length: 60 }, (_, i): Notice => ({
    kind: 'login',
    at: 100 + i,
    read: false,
  }));
  const rows = addNotices(readInbox('one'), logins);
  expect(rows.filter((n) => n.kind === 'welcome')).toHaveLength(1);
  expect(addNotices(rows, logins)).toBe(rows);
});

it('не возвращает удалённое обновление после вытеснения из истории и перезагрузки', () => {
  const update: Notice = { kind: 'update', build: 'b1', version: '1', at: 10, read: false };
  const events = Array.from({ length: 50 }, (_, i): Notice => ({
    kind: 'login',
    at: 100 + i,
    read: true,
  }));
  const rows = addNotices(readInbox('one'), [{ ...update, hidden: true, read: true }, ...events]);
  saveInbox('one', rows);
  const restored = readInbox('one');
  const next = addNotices(restored, [{ ...update, at: 200 }]);
  expect(next).toBe(restored);
  expect(next.some((n) => n.kind === 'update' && !n.hidden)).toBe(false);
  const newer = addNotices(next, [{ ...update, build: 'b2', at: 300 }]);
  expect(newer.at(-1)).toMatchObject({ build: 'b2', read: false });
});

it('при смене текущего сеанса сохраняет одно уведомление и его состояние', () => {
  const prior = { ...session, isCurrent: true };
  const current = { ...prior, id: 'later', createdAt: '2026-03-20T13:00:00Z' };
  const rows = addNotices(readInbox('one'), loginNotices([prior]));
  const old = { ...rows[1], read: true, hidden: true };
  const poll = loginNotices([session, current]);
  const next = addNotices([rows[0], old], poll);
  expect(next.filter((n) => n.at === old.at)).toEqual([{ ...old, kind: 'login' }]);
  expect(addNotices(next, poll)).toBe(next);
  expect(addNotices([rows[0], old, poll[0]], poll)).toEqual(next);
});

it('различает два одновременных входа с одинаковым временем', () => {
  const poll = loginNotices([session, { ...session, id: 'current', isCurrent: true }]);
  const rows = addNotices(readInbox('one'), poll);
  expect(rows).toHaveLength(3);
  expect(addNotices(rows, poll)).toBe(rows);
});
