import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  MessageCircle,
  Search,
  ShieldCheck,
  ChevronRight,
  Bell,
  KeyRound,
  LogIn,
} from 'lucide-react';
import { Modal } from '@/shared/ui';
import { ProfilePanelBar, noticeKey, type Notice } from '@/entities/user';
import { ROUTES } from '@/shared/config/routes';
import { useServiceInbox } from '../model/context';
import { useServiceView } from '../model/useServiceView';
import { ServiceAvatar, ServiceIdentity } from './ServiceIdentity';

const tile =
  'flex min-w-0 cursor-pointer flex-col items-center gap-1.5 rounded-button bg-sheet-2 pt-3 pb-2.5 text-meta text-brand transition-colors duration-fast hover:layer-hover active:layer-press';
const title = (item: Notice, english: boolean) =>
  item.kind === 'announcement' ? ((english && item.en) || item.ru).title : undefined;

export function ServiceProfile({ mobile = false }: { mobile?: boolean }) {
  const { t, i18n } = useTranslation();
  const inbox = useServiceInbox();
  const view = useServiceView();
  const [zoom, setZoom] = useState(false);
  const label = t('profileOf') + ' · CraneApp';
  const body = (
    <aside
      id={mobile ? 'profile-slot' : undefined}
      aria-label={label}
      className="flex h-full flex-col overflow-hidden bg-sheet text-ink"
    >
      <ProfilePanelBar onClose={view.close} onBack={mobile ? view.close : undefined} />
      <div className="styled-scrollbar min-h-0 flex-1 overflow-y-auto pb-[calc(16px+env(safe-area-inset-bottom,0px))]">
        <div className="flex flex-col items-center gap-1.5 px-5 pb-5 text-center">
          <button
            type="button"
            className="mb-2 cursor-zoom-in rounded-full"
            aria-label={t('service.photo')}
            onClick={() => setZoom(true)}
          >
            <ServiceAvatar className="size-24" />
          </button>
          <h2 className="text-section font-semibold text-ink">
            <ServiceIdentity />
          </h2>
          <p className="text-ui text-ink-3">{t('service.title')}</p>
        </div>
        <div className="grid grid-cols-3 gap-2 px-4 pb-5">
          <button type="button" className={tile} onClick={view.close}>
            <MessageCircle size={20} aria-hidden />
            <span className="text-ink-2">{t('service.chat')}</span>
          </button>
          <button type="button" className={tile} onClick={() => view.open('search')}>
            <Search size={20} aria-hidden />
            <span className="text-ink-2">{t('searchShort')}</span>
          </button>
          <Link className={tile} to={ROUTES.SETTINGS_SUBSECTION('account', 'sessions')}>
            <ShieldCheck size={20} aria-hidden />
            <span className="text-ink-2">{t('service.sessions')}</span>
          </Link>
        </div>
        <div className="mx-4 mb-4 flex flex-col gap-0.5 rounded-bubble bg-sheet-2 px-3.5 py-3">
          <span className="text-meta text-ink-3">{t('bio')}</span>
          <span className="text-ui leading-[1.4] text-ink">{t('service.about')}</span>
        </div>
        <h3 className="mx-4 border-b border-divider pb-2 text-ui font-semibold">
          {t('service.history')}
        </h3>
        <div className="flex flex-col gap-0.5 px-2 pt-2">
          {inbox?.rows
            .slice()
            .reverse()
            .map((item) => {
              const Glyph =
                item.kind === 'password'
                  ? KeyRound
                  : item.kind === 'login' || item.kind === 'ownLogin'
                    ? LogIn
                    : Bell;
              const date = new Date(item.at);
              return (
                <button
                  key={noticeKey(item)}
                  type="button"
                  onClick={() => view.jump(noticeKey(item))}
                  className="flex w-full items-center gap-2.5 rounded-button px-2 py-2 text-left hover:layer-hover active:layer-press"
                >
                  <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-brand-soft text-brand">
                    <Glyph size={18} aria-hidden />
                  </span>
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="truncate text-ui font-medium">
                      {title(item, i18n.language.startsWith('en')) ?? t('service.' + item.kind)}
                    </span>
                    <time
                      className="text-meta tabular-nums text-ink-3"
                      dateTime={date.toISOString()}
                    >
                      {date.toLocaleString(i18n.language, {
                        day: 'numeric',
                        month: 'short',
                        hour: '2-digit',
                        minute: '2-digit',
                      })}
                    </time>
                  </span>
                  <ChevronRight className="shrink-0 text-ink-3" size={16} aria-hidden />
                </button>
              );
            })}
        </div>
      </div>
      {zoom && (
        <Modal
          label={t('service.photo')}
          className="w-[min(90vw,512px)] overflow-hidden bg-white"
          onClose={() => setZoom(false)}
        >
          <button
            type="button"
            aria-label={t('service.close')}
            className="block w-full cursor-zoom-out"
            onClick={() => setZoom(false)}
          >
            <img alt="CraneApp" src="/icons/icon-512.png" className="aspect-square w-full" />
          </button>
        </Modal>
      )}
    </aside>
  );
  return mobile ? (
    <Modal
      label={label}
      className="h-dvh max-h-dvh w-screen max-w-full rounded-none bg-sheet pt-[env(safe-area-inset-top,0px)]"
      onClose={view.close}
    >
      {body}
    </Modal>
  ) : (
    body
  );
}
