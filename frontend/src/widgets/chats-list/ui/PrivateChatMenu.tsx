import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Archive,
  ArchiveRestore,
  Bell,
  BellOff,
  BrushCleaning,
  CheckCheck,
  CircleCheck,
  Clock,
  Copy,
  Eye,
  EyeOff,
  Folder,
  FolderInput,
  FolderPlus,
  MessageCircle,
  Pin,
  PinOff,
  Trash2,
} from 'lucide-react';
import { getChatTitle, isChatMuted } from '@/entities/chat';
import { useChatActions, type IChatRowMenuProps } from '@/features/chat-actions';
import { ROUTES } from '@/shared/config/routes';
import { ContextMenu } from '@/shared/ui';
import type { FolderEntry } from '../model/usePrivateList';

interface Props extends IChatRowMenuProps {
  folders: FolderEntry[];
  onFolder: (name?: string) => void;
  onSelect: () => void;
  onHistory: (remove: boolean) => void;
  onUnread: (value: boolean) => void;
}

export function PrivateChatMenu({
  chat,
  pinnedCount,
  x,
  y,
  onClose,
  returnFocusRef,
  folders,
  onFolder,
  onSelect,
  onHistory,
  onUnread,
}: Props) {
  const { t } = useTranslation();
  const [page, setPage] = useState<'main' | 'mute' | 'folder'>('main');
  const actions = useChatActions();
  const muted = isChatMuted(chat);
  const unread = chat.unreadCount > 0 || chat.isMarkedUnread;
  const run = (action: () => void) => () => {
    onClose();
    action();
  };
  const item = 'min-h-10.5 gap-4 px-3 text-[16px] font-normal';
  const Row = ContextMenu.Item;
  return (
    <ContextMenu
      key={page}
      open
      x={x}
      y={y}
      onClose={onClose}
      returnFocusRef={returnFocusRef}
      aria-label={t('chatActionsFor', 'Действия: {{title}}', { title: getChatTitle(chat, t) })}
      className="w-80 max-w-[calc(100vw-16px)] min-w-0 max-h-[calc(100dvh-16px)] gap-0 p-1.5 [&>button>span:first-child]:size-5.5 [&>button>span:first-child>svg]:size-5.5 [&_svg]:stroke-[1.65]"
    >
      {page !== 'main' && (
        <>
          <ContextMenu.Back className={item} onClick={() => setPage('main')} />
          <ContextMenu.Separator />
        </>
      )}
      {page === 'mute' ? (
        <>
          {muted && (
            <Row className={item} icon={<Bell />} onClick={run(() => actions.toggleMute(chat))}>
              {t('unmuteChat', 'Включить уведомления')}
            </Row>
          )}
          {([1, 8, 48, 0] as const).map((hours) => (
            <Row
              key={hours}
              className={item}
              icon={hours ? <Clock /> : <BellOff />}
              onClick={run(() => actions.muteFor(chat, hours))}
            >
              {t(
                'ls.hours' + hours,
                { 1: 'На 1 час', 8: 'На 8 часов', 48: 'На 2 дня', 0: 'Навсегда' }[hours]
              )}
            </Row>
          ))}
          <ContextMenu.Separator />
          <Row
            className={item}
            icon={chat.hideNotificationPreview ? <Eye /> : <EyeOff />}
            onClick={run(() => actions.toggleNotificationPreview(chat))}
          >
            {chat.hideNotificationPreview
              ? t('ls.previewOn', 'Показывать текст')
              : t('ls.previewOff', 'Скрывать текст')}
          </Row>
        </>
      ) : page === 'folder' ? (
        <>
          <Row className={item} icon={<FolderPlus />} onClick={run(() => onFolder())}>
            {t('ls.newFolder', 'Новая папка')}
          </Row>
          {folders.map((f) => (
            <Row
              key={f.name}
              className={item}
              checked={f.ids.includes(chat.id)}
              icon={<Folder />}
              onClick={run(() => onFolder(f.name))}
            >
              {f.name}
            </Row>
          ))}
        </>
      ) : (
        <>
          <Row
            className={item}
            icon={<Copy />}
            onClick={run(() =>
              window.open(
                ROUTES.CHAT_BY_ID(chat.id),
                '_blank',
                'popup,noopener,noreferrer,width=640,height=800'
              )
            )}
          >
            {t('ls.window', 'Открыть в отдельном окне')}
          </Row>
          <ContextMenu.Separator className="mx-0 my-1 h-1" />
          <Row
            className={item}
            icon={chat.isArchived ? <ArchiveRestore /> : <Archive />}
            onClick={run(() => actions.toggleArchive(chat))}
          >
            {chat.isArchived
              ? t('unarchiveChat', 'Вернуть из архива')
              : t('archiveChat', 'Архивировать')}
          </Row>
          {!chat.isArchived && (
            <Row
              className={item}
              icon={chat.isPinned ? <PinOff /> : <Pin />}
              onClick={run(() => actions.togglePin(chat, pinnedCount))}
            >
              {chat.isPinned ? t('unpinChat', 'Открепить') : t('pinChat', 'Закрепить')}
            </Row>
          )}
          <Row
            className={item}
            icon={muted ? <Bell /> : <BellOff />}
            submenu
            onClick={() => setPage('mute')}
          >
            {muted
              ? t('unmuteChat', 'Включить уведомления')
              : t('ls.mute', 'Выключить уведомления')}
          </Row>
          <Row
            className={item}
            icon={unread ? <CheckCheck /> : <MessageCircle />}
            onClick={run(() => {
              if (chat.unreadCount > 0) actions.markRead(chat);
              onUnread(!unread);
            })}
          >
            {unread
              ? t('markRead', 'Отметить как прочитанное')
              : t('ls.unread', 'Пометить как непрочитанное')}
          </Row>
          <Row className={item} icon={<FolderInput />} submenu onClick={() => setPage('folder')}>
            {t('ls.folder', 'Добавить в папку')}
          </Row>
          <Row
            className={item}
            icon={<BrushCleaning />}
            disabled={!chat.lastMessage}
            onClick={run(() => onHistory(false))}
          >
            {t('ls.clear', 'Очистить историю')}
          </Row>
          <Row className={item} icon={<CircleCheck />} onClick={run(onSelect)}>
            {t('ls.select', 'Выбрать чаты')}
          </Row>
          <Row
            className={item}
            variant="danger"
            icon={<Trash2 />}
            onClick={run(() => onHistory(true))}
          >
            {t('deleteChat', 'Удалить чат')}
          </Row>
        </>
      )}
      {page !== 'mute' && <p className="px-3 py-1.5 text-meta text-ink-2">{t('ls.localOnly')}</p>}
    </ContextMenu>
  );
}
