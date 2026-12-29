import { expect, it } from 'vitest';
import { addNotices, noticeKey, type Notice } from '@/entities/user';
import { changeNotices } from './menuActions';

const rows: Notice[] = [
  { kind: 'welcome', at: 10, read: true },
  { kind: 'ownLogin', at: 20, read: true },
];
const [a, b] = rows.map(noticeKey);
it('закрепляет ровно одно уведомление, повторное нажатие снимает закрепление', () => {
  const one = changeNotices(rows, { type: 'pin', key: a });
  const two = changeNotices(one, { type: 'pin', key: b });
  expect(two.filter((n) => n.pinned).map(noticeKey)).toEqual([b]);
  expect(changeNotices(two, { type: 'pin', key: b }).some((n) => n.pinned)).toBe(false);
});
it('заменяет реакцию и снимает её повторным нажатием', () => {
  const one = changeNotices(rows, { type: 'react', key: b, emoji: '❤️' });
  const two = changeNotices(one, { type: 'react', key: b, emoji: '🔥' });
  expect(two[1].reaction).toBe('🔥');
  expect(changeNotices(two, { type: 'react', key: b, emoji: '🔥' })[1].reaction).toBeUndefined();
});
it('удалённые уведомления не появляются при следующей проверке сеансов', () => {
  const hidden = changeNotices(rows, { type: 'delete', keys: [a, b] });
  expect(addNotices(hidden, rows).filter((n) => !n.hidden)).toHaveLength(0);
  expect(
    addNotices(hidden, [{ kind: 'login', at: 30, read: false }]).filter((n) => !n.hidden)
  ).toHaveLength(1);
});
it('непрочитанным становится последнее видимое сообщение', () => {
  const hidden = changeNotices(rows, { type: 'delete', keys: [b] });
  const unread = changeNotices(hidden, { type: 'unread' });
  expect(unread.filter((n) => !n.read).map(noticeKey)).toEqual([a]);
  expect(changeNotices(unread, { type: 'read' }).every((n) => n.read)).toBe(true);
});
