import type { QueryClient } from '@tanstack/react-query';
import { useChatUiStore } from '@/entities/chat';
import { services } from '@/services';
import { patchThreadMessage } from './threadCacheActions';
import type { IMediaItem, IMessageDto } from './types';

/**
 * Скачать вложение ещё раз — «Повторить» под «Не удалось загрузить медиа» (#1062).
 *
 * Неудачу реестр расшифрованного медиа не запоминает, поэтому тот же путь,
 * что при показе ленты, сходит за файлом заново. Историю чата при этом не
 * перезапрашиваем: меняется одно сообщение. Если файл снова не скачался,
 * сообщение получит ту же причину, и кнопка останется.
 */
export async function retryMediaDownload(
  queryClient: QueryClient,
  message: IMessageDto
): Promise<void> {
  const patch = await services.messageService.resolveMediaForDisplay(message.chatId, message);
  // Поля показа вложения есть у IMediaItem, а не у самого IMessageDto.
  const media = { ...patch, mediaPending: false } as Partial<IMediaItem>;
  patchThreadMessage(queryClient, message.chatId, message.id, media);

  // Выделение хранит снимки. Пока шла загрузка, пользователь мог изменить выбор.
  const { selectedMessages, setSelectedMessages } = useChatUiStore.getState();
  const matches = (item: IMessageDto) => item.chatId === message.chatId && item.id === message.id;
  if (selectedMessages.some(matches)) {
    setSelectedMessages(
      selectedMessages.map((item) => (matches(item) ? { ...item, ...media } : item))
    );
  }
}
