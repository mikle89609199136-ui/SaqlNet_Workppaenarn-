import { useState, useEffect, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { noticeKey, type Notice } from '@/entities/user';
import { showToast } from '@/shared/ui';
import { useServiceInbox } from './context';
import type { Command } from './menuActions';

// Текст берём из тех же карточек, что видит пользователь, без кнопок.
// Данные сеанса (устройство, адрес и местоположение) в пересылку не включаем.
function noticeText(node: HTMLElement, forward: boolean) {
  return Array.from(
    node.querySelectorAll<HTMLElement>(
      forward ? 'article h2,article p' : 'article h2,article p,article dl > div'
    )
  )
    .map((el) =>
      el.tagName === 'DIV'
        ? Array.from(el.children)
            .map((c) => c.textContent)
            .join(': ')
        : el.textContent?.trim()
    )
    .filter(Boolean)
    .join('\n');
}

export function useNoticeCommands(
  log: RefObject<HTMLDivElement | null>,
  onForward: (text: string) => void
) {
  const inbox = useServiceInbox();
  const { t, i18n } = useTranslation();
  const [picked, setPicked] = useState<string[]>([]);
  const [reply, setReply] = useState('');
  const [pending, setPending] = useState<string[]>([]);
  const rows = inbox?.rows ?? [];
  const selected = rows.filter((n) => picked.includes(noticeKey(n)));
  const replyTo = rows.find((n) => noticeKey(n) === reply);
  const pinned = rows.find((n) => n.pinned);
  const title = (item: Notice) =>
    item.kind === 'announcement'
      ? ((i18n.language.startsWith('en') && item.en) || item.ru).title
      : t('service.' + item.kind);

  useEffect(() => {
    if (!picked.length && !reply) return;
    const escape = (event: KeyboardEvent) => {
      if (
        event.key !== 'Escape' ||
        event.defaultPrevented ||
        document.querySelector('dialog[open],[role="menu"]')
      )
        return;
      setReply('');
      setPicked([]);
    };
    document.addEventListener('keydown', escape);
    return () => document.removeEventListener('keydown', escape);
  }, [picked, reply]);

  function run(command: Command, item?: Notice) {
    const key = item && noticeKey(item);
    if (command === 'select' && key) {
      setReply('');
      setPicked((old) => (old.includes(key) ? old.filter((k) => k !== key) : [...old, key]));
      return;
    }
    if (command === 'reply' && key) {
      setReply(key);
      return;
    }
    const keys = key && !picked.includes(key) ? [key] : selected.map(noticeKey);
    if (!keys.length) return;
    if (command === 'delete') {
      setPending(keys);
      return;
    }
    const text = Array.from(log.current?.querySelectorAll<HTMLElement>('[data-notice]') ?? [])
      .filter((el) => keys.includes(el.dataset.notice!))
      .map((el) => noticeText(el, command === 'forward'))
      .filter(Boolean)
      .join('\n\n');
    if (!text) return;
    if (command === 'forward') onForward('CraneApp\n' + text);
    if (command === 'copy') {
      if (!navigator.clipboard) {
        showToast('error', t('service.copyFailed'));
        return;
      }
      void navigator.clipboard.writeText(text).then(
        () => showToast('success', t('messageActions.copied')),
        () => showToast('error', t('service.copyFailed'))
      );
    }
    setPicked([]);
  }
  return {
    run,
    selected,
    pinned,
    replyTo,
    title,
    pending,
    clear: () => {
      setReply('');
      setPicked([]);
    },
    cancelDelete: () => setPending([]),
    confirmDelete: () => {
      inbox?.change({ type: 'delete', keys: pending });
      setPending([]);
      setPicked([]);
      setReply('');
    },
  };
}
