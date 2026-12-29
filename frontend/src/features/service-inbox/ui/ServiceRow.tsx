import { ContextMenu, Icon, useContextMenu } from '@/shared/ui';
import { NavLink, useNavigate, useMatch } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { chatRowStyles, onCurrentRow } from '@/entities/chat';
import { ROUTES } from '@/shared/config/routes';
import { useServiceInbox } from '../model/context';
import { ServiceAvatar, ServiceIdentity } from './ServiceIdentity';

export function ServiceRow() {
  const inbox = useServiceInbox();
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const isOpen = useMatch(ROUTES.SERVICE);
  const { contextMenu, handleContextMenu, closeContextMenu, openerRef } = useContextMenu();
  if (!inbox) return null;
  const { prefs, setPrefs } = inbox;
  const run = (action: () => void) => () => {
    closeContextMenu();
    action();
  };
  const last = inbox.rows[inbox.rows.length - 1];
  const unread = inbox.rows.filter((n) => !n.read).length;
  const date = new Date(last?.at ?? 0);
  const time =
    date.toDateString() === new Date().toDateString()
      ? date.toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit' })
      : date.toLocaleDateString(i18n.language, { day: 'numeric', month: 'short' });
  return (
    <>
      <NavLink
        to={ROUTES.SERVICE}
        className={chatRowStyles + ' shrink-0'}
        onContextMenu={handleContextMenu}
        aria-haspopup="menu"
        data-menu={contextMenu?.open ? 'open' : undefined}
      >
        <ServiceAvatar className="size-(--chat-row-avatar)" />
        <span className="flex min-w-0 flex-1 flex-col gap-0.75">
          <span className="flex items-center justify-between gap-2 text-body">
            <ServiceIdentity />
            {prefs.muted && <Icon className="size-3.5" name="bellOff" />}
            {last && (
              <time
                dateTime={date.toISOString()}
                className={'text-meta tabular-nums text-ink-3 ' + onCurrentRow}
              >
                {time}
              </time>
            )}
          </span>
          <span className="flex items-center gap-2">
            <span className={'min-w-0 flex-1 truncate text-ui text-ink-2 ' + onCurrentRow}>
              {!last
                ? t('noMessages')
                : last.kind === 'announcement'
                  ? ((i18n.language.startsWith('en') && last.en) || last.ru).title
                  : t('service.' + last.kind)}
            </span>
            {prefs.pinned && <Icon className="size-3.5" name="pin" />}
            {unread > 0 && (
              <span className="min-w-5 rounded-full bg-brand-fill px-1.5 text-center text-meta font-semibold leading-5 text-on-brand group-aria-[current=page]:bg-white group-aria-[current=page]:text-brand-fill">
                {unread}
              </span>
            )}
          </span>
        </span>
      </NavLink>
      {contextMenu?.open && (
        <ContextMenu
          open
          x={contextMenu.x}
          y={contextMenu.y}
          onClose={closeContextMenu}
          returnFocusRef={openerRef}
          aria-label={t('chatActionsFor', { title: 'CraneApp' })}
        >
          <ContextMenu.Item
            icon={<Icon name="user" />}
            onClick={run(() => navigate(ROUTES.SERVICE + '?profile=1'))}
          >
            {t('service.profile')}
          </ContextMenu.Item>
          {!prefs.archived && (
            <ContextMenu.Item
              icon={<Icon name={prefs.pinned ? 'pinOff' : 'pin'} />}
              onClick={run(() => setPrefs({ pinned: !prefs.pinned }))}
            >
              {t(prefs.pinned ? 'unpinChat' : 'pinChat')}
            </ContextMenu.Item>
          )}
          {last && (
            <ContextMenu.Item
              icon={<Icon name={unread ? 'checkCheck' : 'inbox'} />}
              onClick={run(async () => {
                if (!unread && isOpen) await navigate(ROUTES.CHATS);
                inbox.change({ type: unread ? 'read' : 'unread' });
              })}
            >
              {t(unread ? 'markRead' : 'markUnread')}
            </ContextMenu.Item>
          )}
          <ContextMenu.Item
            icon={<Icon name={prefs.muted ? 'bell' : 'bellOff'} />}
            onClick={run(() => setPrefs({ muted: !prefs.muted }))}
          >
            {t(prefs.muted ? 'unmuteChat' : 'muteChat')}
          </ContextMenu.Item>
          <ContextMenu.Item
            icon={<Icon name={prefs.archived ? 'archiveRestore' : 'archive'} />}
            onClick={run(() => setPrefs({ archived: !prefs.archived }))}
          >
            {t(prefs.archived ? 'unarchiveChat' : 'archiveChat')}
          </ContextMenu.Item>
        </ContextMenu>
      )}
    </>
  );
}
