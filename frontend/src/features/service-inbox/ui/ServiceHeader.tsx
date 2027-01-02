import { type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { RefreshCw } from 'lucide-react';
import { ROUTES } from '@/shared/config/routes';
import { Button, buttonStyles, Icon } from '@/shared/ui';
import { useServiceInbox } from '../model/context';
import { useServiceView } from '../model/useServiceView';
import { ServiceAvatar, ServiceIdentity } from './ServiceIdentity';
import { ServiceSearch } from './ServiceSearch';

export function ServiceHeader({ log }: { log: RefObject<HTMLDivElement | null> }) {
  const { t } = useTranslation();
  const inbox = useServiceInbox();
  const view = useServiceView();
  if (!inbox) return null;
  return (
    <header className="z-5 flex h-16 shrink-0 items-center gap-1.5 border-b border-divider bg-chat-bg px-1.5 max-md:sticky max-md:top-0 max-md:h-[calc(64px+env(safe-area-inset-top,0px))] max-md:pt-[env(safe-area-inset-top,0px)]">
      {view.search ? (
        <ServiceSearch log={log} close={view.close} />
      ) : (
        <>
          <Link
            aria-label={t('backToChats')}
            className={buttonStyles({ variant: 'accent', iconOnly: true, className: 'md:hidden' })}
            to={ROUTES.CHATS}
          >
            <Icon className="size-5.5 rotate-180 stroke-2" name="chevronRight" />
          </Link>
          <button
            type="button"
            aria-controls="profile-slot"
            aria-expanded={view.profile}
            aria-label={'CraneApp — ' + t(view.profile ? 'hideProfile' : 'openProfile')}
            className="flex h-13 min-w-0 flex-1 cursor-pointer items-center gap-3 rounded-button pr-3 pl-1.5 text-left transition-colors duration-fast hover:layer-hover aria-expanded:bg-sheet-2 focus-visible:outline-2 focus-visible:outline-brand focus-visible:outline-offset-2"
            onClick={() => (view.profile ? view.close() : view.open('profile'))}
          >
            <ServiceAvatar className="size-10" />
            <span className="flex min-w-0 flex-1 flex-col gap-px">
              <span className="flex text-subtitle leading-[1.25] font-semibold">
                <ServiceIdentity />
              </span>
              <span className="truncate text-caption leading-[1.3] text-ink-2">
                <span className="hidden min-[410px]:inline">{t('service.title')}</span>
                <span className="min-[410px]:hidden">{t('service.shortTitle')}</span>
              </span>
            </span>
          </button>
          <div className="flex shrink-0 items-center gap-0.5">
            <Button
              aria-label={t('messageSearch.open')}
              title={t('messageSearch.open')}
              iconOnly
              onClick={() => view.open('search')}
              variant="ghost"
            >
              <Icon className="size-5" name="search" />
            </Button>
            <Button
              aria-label={t('service.refresh')}
              title={t('service.refresh')}
              iconOnly
              disabled={inbox.checking}
              onClick={inbox.retry}
              variant="ghost"
            >
              <RefreshCw size={18} aria-hidden className={inbox.checking ? 'animate-spin' : ''} />
            </Button>
          </div>
        </>
      )}
    </header>
  );
}
