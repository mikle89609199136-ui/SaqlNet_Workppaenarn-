import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nextProvider } from 'react-i18next';
import { afterEach, expect, it, vi } from 'vitest';
import { testI18n } from '@/test/harness/i18n';
import { makeChat, makeMessage } from '@/test/fixtures';
import { services } from '@/services/serviceContainer';
import { clearToasts, getToasts } from '@/shared/ui';
import { usePrivateList } from './usePrivateList';

const key = 'craneapp.private-list.v1.test-owner';
const chat = makeChat({
  id: 'dm',
  type: 'private',
  unreadCount: 2,
  lastMessage: makeMessage({ id: 'last' }),
});
const initial = { folders: [], unread: ['dm'], keepEmpty: [] };
function setup() {
  localStorage.setItem(key, JSON.stringify(initial));
  const client = new QueryClient();
  return renderHook(() => usePrivateList('test-owner'), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={testI18n}>
          <MemoryRouter>{children}</MemoryRouter>
        </I18nextProvider>
      </QueryClientProvider>
    ),
  }).result;
}
afterEach(() => {
  vi.restoreAllMocks();
  localStorage.removeItem(key);
  clearToasts();
});

it('при успешной очистке сохраняет папку, созданную во время запроса', async () => {
  const clear = vi.spyOn(services.chatService, 'clearPrivateHistory').mockResolvedValue(undefined);
  const list = setup();
  act(() => {
    list.current.ask({ chat, remove: false });
    list.current.createFor('dm');
  });
  await act(async () => {
    const pending = list.current.confirm();
    list.current.saveFolder('Работа');
    await pending;
  });
  expect(clear).toHaveBeenCalledWith('dm', 'last', false);
  expect(list.current.question).toBeNull();
  expect(list.current.prefs).toEqual({
    folders: [{ name: 'Работа', ids: ['dm'] }],
    unread: [],
    keepEmpty: ['dm'],
  });
});

it('при ошибке сервера сохраняет настройки и допускает повторную попытку', async () => {
  vi.spyOn(services.chatService, 'clearPrivateHistory').mockRejectedValue(new Error('offline'));
  const list = setup();
  act(() => list.current.ask({ chat, remove: true }));
  await act(() => list.current.confirm());
  expect(list.current.prefs).toEqual(initial);
  expect(list.current.question?.chat.id).toBe('dm');
  expect(list.current.busy).toBe(false);
  expect(getToasts()).toHaveLength(1);
});

it('при групповом прочтении не затирает изменения другой вкладки', async () => {
  vi.spyOn(services.chatService, 'markChatRead').mockResolvedValue({});
  const list = setup();
  act(() => list.current.select(['dm']));
  const folders = [{ name: 'Вторая вкладка', ids: ['other'] }];
  await act(async () => {
    const pending = list.current.batch([chat], 'read');
    localStorage.setItem(key, JSON.stringify({ ...initial, folders, unread: ['dm', 'other'] }));
    await pending;
  });
  expect(JSON.parse(localStorage.getItem(key)!)).toEqual({
    ...initial,
    folders,
    unread: ['other'],
  });
});

it('переименовывает папку с сохранением состава и удаляет только папку', () => {
  const list = setup();
  act(() => list.current.createFor('dm'));
  act(() => {
    list.current.saveFolder('Старая');
  });
  act(() => {
    list.current.saveFolder('Новая', 'Старая');
  });
  expect(list.current.folder).toEqual({ name: 'Новая', ids: ['dm'] });
  act(() => list.current.deleteFolder('Новая'));
  expect(list.current.prefs).toEqual(initial);
});
