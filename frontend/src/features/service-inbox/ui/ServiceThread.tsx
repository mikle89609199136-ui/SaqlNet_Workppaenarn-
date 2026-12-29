import { useEffect, useEffectEvent, useRef } from 'react';
import { SecurityMessage } from './SecurityMessage';
import { NoticeActions } from './NoticeActions';
import { NoticeReply } from './NoticeReply';
import { useNoticeCommands } from '../model/useNoticeCommands';
import { useServiceView } from '../model/useServiceView';
import { ConfirmDialog } from '@/shared/ui';
import { Pin, X, Trash2, Copy, Forward, ChevronRight, LockKeyhole } from 'lucide-react';
import { Link, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { noticeKey, type Notice, type LoginSession } from '@/entities/user';
import { ROUTES } from '@/shared/config/routes';
import { useServiceInbox } from '../model/context';
import { ServiceHeader } from './ServiceHeader';

function Message({ item }: { item: Notice }) {
  const { t, i18n } = useTranslation();
  const isUpdate = item.kind === 'update';
  const post =
    item.kind === 'announcement' ? (i18n.language.startsWith('en') && item.en) || item.ru : null;
  const date = new Date(item.at);

  return (
    <article className="w-fit max-w-[min(280px,100%)] md:max-w-[380px] lg:max-w-[440px] xl:max-w-[520px]">
      <div className="message-bubble rounded-bubble rounded-bl-control bg-bubble-in px-3 py-(--chat-bubble-py) text-body leading-[1.45] text-ink">
        <h2 className="mb-1 font-semibold">{post?.title ?? t('service.' + item.kind)}</h2>
        <p className="whitespace-pre-line [overflow-wrap:anywhere]">
          {post?.body ??
            t('service.' + item.kind + 'Body', { version: isUpdate ? item.version : '' })}
        </p>

        <div className="mt-2 flex items-end justify-between gap-3">
          <p className="text-ui text-ink-2">{!post && t('service.' + item.kind + 'Hint')}</p>
          {item.kind !== 'welcome' && (
            <time
              dateTime={date.toISOString()}
              className="shrink-0 text-meta tabular-nums text-ink-3"
            >
              {date.toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit' })}
            </time>
          )}
        </div>
      </div>
      {isUpdate && (
        <Link
          className="mt-1 flex min-h-11 items-center justify-center gap-1 rounded-button bg-sheet px-4 py-2 text-ui font-semibold text-brand shadow-sm hover:layer-hover"
          to={ROUTES.SETTINGS_SECTION('about')}
        >
          {t('service.openUpdate')}
          <ChevronRight aria-hidden size={16} />
        </Link>
      )}
    </article>
  );
}

interface Props {
  onForward: (text: string) => void;
  onEnd: (session: LoginSession) => void;
  problem: string | null;
  dismiss: () => void;
}

export function ServiceThread({ onEnd, problem, dismiss, onForward }: Props) {
  const { t, i18n } = useTranslation();
  const inbox = useServiceInbox();
  const log = useRef<HTMLDivElement>(null);
  const location = useLocation();
  const commands = useNoticeCommands(log, onForward);
  const { pinned, selected, replyTo } = commands;
  const view = useServiceView();
  const last = inbox?.rows.at(-1);
  const lastKey = last && noticeKey(last);

  const hasSessions = !!inbox?.sessions;
  const statusChanged = inbox?.waiting || inbox?.failed;
  useEffect(() => {
    const node = log.current;
    if (node) node.scrollTop = node.scrollHeight;
  }, [lastKey, hasSessions, statusChanged]);

  useEffect(() => {
    const key = location.state?.notice;
    if (!key) return;
    const node = Array.from(log.current?.querySelectorAll<HTMLElement>('[data-notice]') ?? [])
      .find((el) => el.dataset.notice === key)
      ?.querySelector('article');
    if (!node) return;
    node.scrollIntoView?.({ block: 'center' });
    node.dataset.match = 'true';
    const clear = () => {
      delete node.dataset.match;
    };
    const timer = setTimeout(clear, 1800);
    return () => {
      clearTimeout(timer);
      clear();
    };
  }, [location.key, location.state]);

  // Смена реакции или ручная отметка «не прочитано» не является
  // открытием чата. Читаем при входе, поступлении сообщений и возврате.
  const visibleKeys = JSON.stringify(inbox?.rows.map(noticeKey));
  const readVisible = useEffectEvent(() => {
    if (!document.hidden && inbox?.rows.some((n) => !n.read)) inbox.markRead();
  });
  useEffect(() => {
    const read = () => readVisible();
    read();
    document.addEventListener('visibilitychange', read);
    return () => document.removeEventListener('visibilitychange', read);
  }, [visibleKeys]);

  if (!inbox) return null;
  return (
    <main className="thread-page bg-chat-bg">
      <ServiceHeader log={log} />
      {pinned && (
        <div className="flex items-center gap-2 border-b border-divider bg-sheet px-4 py-2">
          <Pin className="shrink-0 text-brand" size={17} aria-hidden />
          <button
            type="button"
            className="min-w-0 flex-1 text-left"
            onClick={() => view.jump(noticeKey(pinned))}
          >
            <div className="text-meta font-semibold text-brand">{t('pinnedMessages.default')}</div>
            <div className="truncate text-ui">{commands.title(pinned)}</div>
          </button>
          <button
            type="button"
            aria-label={t('messageActions.unpin')}
            className="p-2 text-ink-2"
            onClick={() => inbox.change({ type: 'pin', key: noticeKey(pinned) })}
          >
            <X size={17} />
          </button>
        </div>
      )}
      {problem && (
        <div
          role="alert"
          className="flex items-center justify-between gap-2 bg-warn-soft px-4 py-2 text-ui text-ink"
        >
          {problem}
          <button type="button" className="font-semibold text-brand" onClick={dismiss}>
            {t('service.close')}
          </button>
        </div>
      )}
      <div
        className="thread-messages styled-scrollbar relative flex min-h-0 flex-1 flex-col overflow-y-auto px-3 pt-2 pb-3 md:px-4.5 lg:px-5.5 xl:px-7 [&_article[data-match]]:ring-2 [&_article[data-match]]:ring-brand [&_article[data-match]]:rounded-bubble"
        ref={log}
        role="log"
        aria-label={t('service.title')}
      >
        <div className="mt-auto flex w-full shrink-0 flex-col gap-2">
          {!inbox.rows.length && (
            <p className="py-6 text-center text-ui text-ink-2">{t('noMessages')}</p>
          )}
          {inbox.rows.map((item, index) => {
            const date = new Date(item.at);
            const separator =
              !index || new Date(inbox.rows[index - 1].at).toDateString() !== date.toDateString();
            const security =
              item.kind === 'login' || item.kind === 'ownLogin' || item.kind === 'password';
            return (
              <div key={noticeKey(item)} data-notice={noticeKey(item)}>
                {item.kind !== 'welcome' &&
                  (separator || inbox.rows[index - 1]?.kind === 'welcome') && (
                    <div className="mb-3 text-center">
                      <time
                        className="inline-block rounded-full bg-sheet/90 px-3 py-1 text-meta font-medium text-ink-2"
                        dateTime={date.toISOString()}
                      >
                        {date.toLocaleDateString(i18n.language, {
                          day: 'numeric',
                          month: 'long',
                          year: 'numeric',
                        })}
                      </time>
                    </div>
                  )}
                <NoticeActions
                  item={item}
                  choosing={!!selected.length}
                  selected={selected.includes(item)}
                  run={(command) => commands.run(command, item)}
                >
                  {security ? (
                    <SecurityMessage item={item} onEnd={onEnd} />
                  ) : (
                    <Message item={item} />
                  )}
                </NoticeActions>
              </div>
            );
          })}
          {inbox.waiting && (
            <p role="status" className="rounded-button bg-sheet p-3 text-ui text-ink-2">
              {t('service.waiting')}
            </p>
          )}
          {inbox.failed && !inbox.waiting && (
            <p role="status" className="rounded-button bg-sheet p-3 text-ui text-ink-2">
              {t('service.failed')}{' '}
              <button className="font-semibold text-brand" type="button" onClick={inbox.retry}>
                {t('service.retry')}
              </button>
            </p>
          )}
        </div>
      </div>
      <ConfirmDialog
        danger
        open={commands.pending.length > 0}
        title={t('deleteMessages.title', { count: commands.pending.length })}
        confirmLabel={t('delete')}
        onConfirm={commands.confirmDelete}
        onCancel={commands.cancelDelete}
      >
        {t('service.deleteHint')}
      </ConfirmDialog>
      {replyTo ? (
        <NoticeReply
          key={noticeKey(replyTo)}
          title={commands.title(replyTo)}
          close={commands.clear}
        />
      ) : selected.length ? (
        <footer className="flex items-center gap-1 bg-sheet px-3 py-2 text-brand">
          <button type="button" aria-label={t('cancel')} className="p-2" onClick={commands.clear}>
            <X size={20} />
          </button>
          <span className="mr-auto text-ui font-semibold">
            {t('service.selected', { count: selected.length })}
          </span>
          <button
            type="button"
            aria-label={t('service.copyText')}
            className="p-2"
            onClick={() => commands.run('copy')}
          >
            <Copy size={19} />
          </button>
          <button
            type="button"
            aria-label={t('messageActions.forward')}
            className="p-2"
            onClick={() => commands.run('forward')}
          >
            <Forward size={20} />
          </button>
          <button
            type="button"
            aria-label={t('delete')}
            className="p-2 text-danger"
            onClick={() => commands.run('delete')}
          >
            <Trash2 size={19} />
          </button>
        </footer>
      ) : (
        <footer className="flex shrink-0 items-center justify-center gap-2 bg-sheet px-3 pt-3.5 pb-[calc(14px+env(safe-area-inset-bottom,0px))] text-center text-ui text-ink-2">
          <LockKeyhole size={15} aria-hidden />
          {t('service.readOnly')}
        </footer>
      )}
    </main>
  );
}
