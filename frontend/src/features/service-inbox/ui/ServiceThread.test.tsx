import { it, vi, expect } from 'vitest';
import { render } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { ServiceThread } from './ServiceThread';
import { ServiceContext } from '../model/context';
import type { Notice } from '@/entities/user';

it('загрузка сеансов не сбрасывает позицию чтения', () => {
  const rows: Notice[] = [
    { kind: 'welcome', at: 10, read: true },
    { kind: 'update', at: 100, read: true, version: '1', build: 'b' },
  ];
  const inbox = {
    rows,
    prefs: { pinned: false, archived: false, muted: false },
    setPrefs: vi.fn(),
    change: vi.fn(),
    failed: false,
    waiting: false,
    retry: vi.fn(),
    markRead: vi.fn(),
  };
  const page = (loading: boolean) => (
    <MemoryRouter initialEntries={['/chats/craneapp']}>
      <ServiceContext.Provider
        value={{ ...inbox, checking: loading, sessions: loading ? undefined : [] }}
      >
        <ServiceThread onForward={vi.fn()} onEnd={vi.fn()} problem={null} dismiss={vi.fn()} />
      </ServiceContext.Provider>
    </MemoryRouter>
  );
  const { getByRole, rerender } = render(page(true));
  const log = getByRole('log');
  Object.defineProperty(log, 'scrollHeight', { value: 1200 });
  log.scrollTop = 70;
  rerender(page(false));
  expect(log.scrollTop).toBe(70);
});
