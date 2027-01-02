import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { useMessageSearchStore } from '@/features/message-search';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { useProfileStore } from '@/entities/user';
import { ChatsPage as Page } from './ChatsPage';

function ChatsPage() {
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
  );
  return (
    <QueryClientProvider client={client}>
      <Page />
    </QueryClientProvider>
  );
}

let mockIsMobile = false;
let mockChatId: string | undefined;

vi.mock('@/shared/lib', async (importOriginal) => {
  const actual = await importOriginal<Record<string, unknown>>();
  return {
    ...actual,
    useIsMobile: () => mockIsMobile,
    usePaneWidth: () => ({
      width: 360,
      custom: false,
      setWidth: vi.fn(),
      remember: vi.fn(),
      nudge: vi.fn(),
      jump: vi.fn(),
    }),
  };
});

vi.mock('@/widgets/chats-list', async () => ({
  clearPrivateUnread: (await import('@/widgets/chats-list/model/usePrivateList'))
    .clearPrivateUnread,
  ChatsList: () => <div data-testid="chats-list">Список чатов</div>,
}));

vi.mock('@/features/group-management', () => ({
  CreateGroupModal: () => <div data-testid="create-group-modal">Создание группы</div>,
}));

// В общем воркере не загружаем GroupInfoModal с подменённым useParams.
vi.mock('@/widgets/group-info', () => ({
  GroupInfoPanel: () => null,
}));

vi.mock('@/features/user-profile', () => ({
  UserProfilePanel: () => <div data-testid="user-profile-panel">Профиль пользователя</div>,
}));

vi.mock('react-router-dom', async (importOriginal) => {
  const actual = await importOriginal<Record<string, unknown>>();
  return {
    ...actual,
    useParams: () => ({ chatId: mockChatId }),
    /* Тред открывает профиль через контекст — так же поступает и
       заглушка, чтобы проверять панель без настоящего треда. */
    Outlet: ({ context }: { context: { onProfileStateChange: (state: unknown) => void } }) => (
      <div data-testid="outlet">
        Контент треда
        <button
          onClick={() => context.onProfileStateChange({ isOpen: true, userId: 'u-1', chat: null })}
          type="button"
        >
          Открыть профиль
        </button>
      </div>
    ),
  };
});

describe('ChatsPage', () => {
  beforeEach(() => {
    mockIsMobile = false;
    mockChatId = undefined;
    vi.clearAllMocks();
  });

  it('на телефоне снимает ручную отметку при прямом входе в чат без списка', () => {
    mockIsMobile = true;
    mockChatId = 'dm';
    const key = 'craneapp.private-list.v1.owner';
    const user = useProfileStore.getState().user;
    useProfileStore.setState({ user: { id: 'owner' } as NonNullable<typeof user> });
    localStorage.setItem(
      key,
      JSON.stringify({ folders: [], unread: ['dm', 'other'], keepEmpty: [] })
    );
    try {
      render(
        <MemoryRouter initialEntries={['/chats/dm']}>
          <ChatsPage />
        </MemoryRouter>
      );
      expect(screen.queryByTestId('chats-list')).toBeNull();
      expect(JSON.parse(localStorage.getItem(key)!).unread).toEqual(['other']);
    } finally {
      localStorage.removeItem(key);
      act(() => useProfileStore.setState({ user }));
    }
  });

  it('показывает служебный профиль в правой панели и закрывает по Escape', () => {
    const { container } = render(
      <MemoryRouter initialEntries={['/chats/craneapp?profile=1']}>
        <ChatsPage />
      </MemoryRouter>
    );
    const slot = container.querySelector('#profile-slot');
    expect(slot).toHaveAttribute('data-state', 'open');
    expect(screen.getByRole('complementary', { name: /CraneApp/ })).toBeInTheDocument();
    expect(screen.queryByTestId('user-profile-panel')).not.toBeInTheDocument();
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(slot).toHaveAttribute('data-state', 'closed');
  });

  it('на телефоне не монтирует читающий уведомления тред до закрытия профиля', () => {
    mockIsMobile = true;
    render(
      <MemoryRouter initialEntries={['/chats/craneapp?profile=1']}>
        <ChatsPage />
      </MemoryRouter>
    );
    expect(screen.getByRole('dialog', { name: /CraneApp/ })).toBeInTheDocument();
    expect(screen.queryByTestId('outlet')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Закрыть профиль' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByTestId('outlet')).toBeInTheDocument();
  });

  describe('поиск по переписке (#841)', () => {
    const renderPage = () =>
      render(
        <MemoryRouter>
          <ChatsPage />
        </MemoryRouter>
      );

    it('смена ширины окна не закрывает поиск', () => {
      mockChatId = 'chat-1';
      const { rerender } = renderPage();
      act(() => useMessageSearchStore.getState().open('chat-1'));

      mockIsMobile = true;
      rerender(
        <MemoryRouter>
          <ChatsPage />
        </MemoryRouter>
      );

      expect(useMessageSearchStore.getState().chatId).toBe('chat-1');
    });

    it('другой чат или уход из чатов закрывают поиск', () => {
      mockChatId = 'chat-1';
      const { rerender, unmount } = renderPage();
      act(() => useMessageSearchStore.getState().open('chat-1'));

      mockChatId = 'chat-2';
      rerender(
        <MemoryRouter>
          <ChatsPage />
        </MemoryRouter>
      );
      expect(useMessageSearchStore.getState().chatId).toBeNull();

      act(() => useMessageSearchStore.getState().open('chat-2'));
      unmount();
      expect(useMessageSearchStore.getState().chatId).toBeNull();
    });
  });

  it('рендерит десктопную раскладку с панелью чатов и ресайзером', () => {
    render(
      <MemoryRouter>
        <ChatsPage />
      </MemoryRouter>
    );

    expect(screen.getByTestId('chats-list')).toBeInTheDocument();
    expect(
      screen.getByRole('separator', { name: /изменить ширину списка чатов/i })
    ).toBeInTheDocument();
    expect(screen.getByTestId('outlet')).toBeInTheDocument();
  });

  describe('правая панель (#818)', () => {
    function setReducedMotion(reduce: boolean) {
      vi.stubGlobal(
        'matchMedia',
        vi.fn().mockImplementation((query: string) => ({
          matches: reduce && query.includes('reduced-motion'),
          media: query,
          addEventListener: vi.fn(),
          removeEventListener: vi.fn(),
        }))
      );
    }

    function renderPage() {
      const { container } = render(
        <MemoryRouter>
          <ChatsPage />
        </MemoryRouter>
      );
      // Место панели — единственный элемент с состоянием на странице.
      const slot = container.querySelector('[data-state]')!;
      return { slot };
    }

    beforeEach(() => vi.useFakeTimers());
    afterEach(() => {
      vi.unstubAllGlobals();
      vi.useRealTimers();
    });

    it('выезжает при открытии профиля и уезжает с анимацией', () => {
      setReducedMotion(false);
      const { slot } = renderPage();

      expect(slot).toHaveAttribute('data-state', 'closed');
      expect(screen.queryByTestId('user-profile-panel')).not.toBeInTheDocument();

      fireEvent.click(screen.getByRole('button', { name: 'Открыть профиль' }));
      expect(slot).toHaveAttribute('data-state', 'open');
      expect(screen.getByTestId('user-profile-panel')).toBeInTheDocument();

      // Затемнение закрывает панель — там, где она ложится поверх.
      fireEvent.click(screen.getByRole('button', { name: 'Закрыть панель' }));
      expect(slot).toHaveAttribute('data-state', 'closed');
      // Содержимое остаётся, пока панель уезжает, — иначе уезжала бы пустая рамка.
      expect(screen.getByTestId('user-profile-panel')).toBeInTheDocument();

      act(() => vi.advanceTimersByTime(320));
      expect(screen.queryByTestId('user-profile-panel')).not.toBeInTheDocument();
    });

    it('без анимации закрывается сразу, если движение уменьшено', () => {
      setReducedMotion(true);
      renderPage();

      fireEvent.click(screen.getByRole('button', { name: 'Открыть профиль' }));
      fireEvent.click(screen.getByRole('button', { name: 'Закрыть панель' }));
      act(() => vi.advanceTimersByTime(0));

      expect(screen.queryByTestId('user-profile-panel')).not.toBeInTheDocument();
    });
  });

  it('рендерит только список чатов в мобильном режиме без выбранного чата', () => {
    mockIsMobile = true;

    render(
      <MemoryRouter>
        <ChatsPage />
      </MemoryRouter>
    );

    expect(screen.getByTestId('chats-list')).toBeInTheDocument();
    expect(screen.queryByRole('separator')).not.toBeInTheDocument();
    expect(screen.queryByTestId('outlet')).not.toBeInTheDocument();
  });
});
