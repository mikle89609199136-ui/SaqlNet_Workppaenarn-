import { useEffect, useEffectEvent, useRef, useState } from 'react';
import { useMatch, useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { chatKeys } from '@/entities/chat';
import { services } from '@/services/serviceContainer';
import { ROUTES } from '@/shared/config/routes';
import { showToast } from '@/shared/ui';
import type { IChatDto } from '@/types';

const ids = z.array(z.string());
const schema = z.object({
  folders: z.array(z.object({ name: z.string().trim().min(1).max(40), ids })),
  unread: ids,
  keepEmpty: ids,
});
type Prefs = z.infer<typeof schema>;
export type FolderEntry = Prefs['folders'][number];

const prefsKey = (owner: string | undefined) => 'craneapp.private-list.v1.' + owner;

function load(key: string): Prefs {
  try {
    const prefs = schema.safeParse(JSON.parse(localStorage.getItem(key) ?? 'null'));
    if (prefs.success) return prefs.data;
  } catch {
    /* Хранилище отключено. */
  }
  return { folders: [], unread: [], keepEmpty: [] };
}
function include(list: string[], id: string, yes: boolean) {
  return yes ? [...new Set([...list, id])] : list.filter((x) => x !== id);
}
// На телефоне при переходе из звонков или по прямой ссылке список уже размонтирован.
export function clearPrivateUnread(owner: string, id: string) {
  const key = prefsKey(owner);
  const prefs = load(key);
  if (!prefs.unread.includes(id)) return;
  try {
    localStorage.setItem(
      key,
      JSON.stringify({ ...prefs, unread: include(prefs.unread, id, false) })
    );
  } catch {
    // Браузер может запретить запись.
  }
}

export function usePrivateList(owner: string | undefined) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const navigate = useNavigate();
  const current = useMatch('/chats/:chatId')?.params.chatId;
  const key = prefsKey(owner);
  const temporary = useRef<Prefs | null>(null);
  const [prefs, setPrefs] = useState(() => load(key));
  const [folder, setFolder] = useState('');
  const [selection, select] = useState<string[]>([]);
  const [creating, createFor] = useState('');
  const [question, ask] = useState<{ chat: IChatDto; remove: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const active = prefs.folders.find((f) => f.name === folder);

  // За время запроса настройки могли измениться в этом окне или другой вкладке.
  function latest() {
    return temporary.current ?? load(key);
  }
  function save(next: Prefs) {
    setPrefs(next);
    temporary.current = next;
    if (!owner) return;
    try {
      localStorage.setItem(key, JSON.stringify(next));
      temporary.current = null;
    } catch {
      showToast('warning', t('ls.temporary', 'Изменения сохранятся только до закрытия страницы.'));
    }
  }
  useEffect(() => {
    function sync(event: StorageEvent) {
      if (event.key === key || event.key === null) {
        temporary.current = null;
        setPrefs(load(key));
      }
    }
    window.addEventListener('storage', sync);
    return () => window.removeEventListener('storage', sync);
  }, [key]);
  function mark(id: string, value: boolean) {
    if (value && current === id) void navigate(ROUTES.CHATS);
    const prefs = latest();
    if (prefs.unread.includes(id) !== value)
      save({ ...prefs, unread: include(prefs.unread, id, value) });
  }
  const readOpened = useEffectEvent((id: string) => mark(id, false));
  useEffect(() => {
    if (!current) return;
    const frame = requestAnimationFrame(() => readOpened(current));
    return () => cancelAnimationFrame(frame);
  }, [current]);

  function changeFolder(id: string, name?: string) {
    if (!name) {
      createFor(id);
      return;
    }
    const prefs = latest();
    const folders = prefs.folders.map((f) =>
      f.name !== name ? f : { ...f, ids: include(f.ids, id, !f.ids.includes(id)) }
    );
    save({ ...prefs, folders });
  }
  function saveFolder(name: string, previous?: string) {
    const prefs = latest();
    const title = name.trim();
    if (
      !title ||
      title.length > 40 ||
      prefs.folders.some(
        (f) => f.name !== previous && f.name.toLocaleLowerCase() === title.toLocaleLowerCase()
      )
    )
      return false;
    if (previous) {
      if (!prefs.folders.some((f) => f.name === previous)) return false;
      save({
        ...prefs,
        folders: prefs.folders.map((f) => (f.name === previous ? { ...f, name: title } : f)),
      });
      setFolder(title);
    } else {
      save({ ...prefs, folders: [...prefs.folders, { name: title, ids: [creating] }] });
    }
    createFor('');
    return true;
  }
  function deleteFolder(name: string) {
    const prefs = latest();
    save({ ...prefs, folders: prefs.folders.filter((f) => f.name !== name) });
    setFolder('');
  }
  async function refresh() {
    await Promise.all(
      [chatKeys.list(), chatKeys.archived()].map((queryKey) =>
        client.invalidateQueries({ queryKey })
      )
    );
  }
  async function confirm() {
    if (!question || busy) return;
    const { chat, remove } = question;
    setBusy(true);
    try {
      await services.chatService.clearPrivateHistory(chat.id, chat.lastMessage?.id, remove);
      const prefs = latest();
      save({
        unread: include(prefs.unread, chat.id, false),
        keepEmpty: include(prefs.keepEmpty, chat.id, !remove),
        folders: remove
          ? prefs.folders.map((f) => ({ ...f, ids: include(f.ids, chat.id, false) }))
          : prefs.folders,
      });
      if (remove && current === chat.id) void navigate(ROUTES.CHATS, { replace: true });
      await Promise.all([refresh(), client.resetQueries({ queryKey: chatKeys.detail(chat.id) })]);
      ask(null);
    } catch {
      showToast('error', t('actionFailed', 'Не получилось'));
    } finally {
      setBusy(false);
    }
  }
  async function batch(rows: IChatDto[], action: 'read' | 'archive') {
    if (busy) return;
    setBusy(true);
    try {
      const items = rows.filter((c) => selection.includes(c.id) && c.type === 'private');
      const results = await Promise.allSettled(
        items.map((chat) => {
          if (action === 'read')
            return chat.unreadCount > 0
              ? services.chatService.markChatRead(chat.id)
              : Promise.resolve();
          return chat.isArchived
            ? services.chatService.unarchiveChat(chat.id)
            : services.chatService.archiveChat(chat.id);
        })
      );
      const done = items.filter((_, i) => results[i].status === 'fulfilled').map((c) => c.id);
      const failed = items.filter((_, i) => results[i].status === 'rejected').map((c) => c.id);
      if (action === 'read') {
        const prefs = latest();
        save({ ...prefs, unread: prefs.unread.filter((id) => !done.includes(id)) });
      }
      select(failed);
      if (failed.length) showToast('error', t('actionFailed', 'Не получилось'));
      await refresh();
    } finally {
      setBusy(false);
    }
  }
  useEffect(() => {
    if (!selection.length) return;
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') select([]);
    };
    document.addEventListener('keydown', escape);
    return () => document.removeEventListener('keydown', escape);
  }, [selection.length]);
  return {
    prefs,
    folder: active,
    setFolder,
    selection,
    select,
    creating,
    createFor,
    question,
    ask,
    busy,
    mark,
    changeFolder,
    saveFolder,
    deleteFolder,
    confirm,
    batch,
  };
}
export type PrivateList = ReturnType<typeof usePrivateList>;
