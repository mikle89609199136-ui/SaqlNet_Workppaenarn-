import { QueryClient } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { useChatUiStore } from '@/entities/chat';
import { makeMessage } from '@/test/fixtures';
import { services } from '@/services';
import { retryMediaDownload } from './retryMediaDownload';

afterEach(() => {
  vi.restoreAllMocks();
  useChatUiStore.getState().setSelectedMessages([]);
});

it('обновляет фото, выбранное во время загрузки, и сохраняет остальные сообщения', async () => {
  const photo = { ...makeMessage({ type: 'image' }), mediaPending: true, mediaUrl: null };
  const other = makeMessage({ id: photo.id, chatId: 'other-chat' });
  vi.spyOn(services.messageService, 'resolveMediaForDisplay').mockResolvedValue({
    mediaUrl: 'blob:ready',
    mediaUnavailable: false,
    mediaEncrypted: true,
    mediaOriginalUrl: '/api/v2/media/photo',
  });
  const download = retryMediaDownload(new QueryClient(), photo);
  useChatUiStore.getState().setSelectedMessages([other, photo]);
  await download;
  expect(useChatUiStore.getState().selectedMessages).toEqual([
    other,
    expect.objectContaining({ id: photo.id, mediaPending: false, mediaUrl: 'blob:ready' }),
  ]);
});
