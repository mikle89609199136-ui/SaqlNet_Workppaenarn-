import { KeyRound, ShieldAlert, ShieldCheck, ShieldQuestion, MonitorOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { matchLogin, type LoginSession, type Notice } from '@/entities/user';
import { cn, describeDevice } from '@/shared/lib';
import { ROUTES } from '@/shared/config/routes';
import { useServiceInbox } from '../model/context';

interface Props {
  item: Notice;
  onEnd: (session: LoginSession) => void;
}

function known(value?: string) {
  const text = value?.trim();
  return text && !/^(unknown|n\/a|неизвестно)$/i.test(text) ? text : null;
}

export function SecurityMessage({ item, onEnd }: Props) {
  const { t, i18n } = useTranslation();
  const inbox = useServiceInbox();
  const session = matchLogin(item, inbox?.sessions);
  const password = item.kind === 'password';
  const date = new Date(item.at);
  const ended =
    !!inbox?.sessions?.some((s) => s.isCurrent === true) &&
    !inbox.sessions.some((s) => Date.parse(s.createdAt) === item.at);
  const other = session?.isCurrent === false;
  const status = password
    ? 'password'
    : session
      ? other
        ? 'other'
        : 'current'
      : ended
        ? 'ended'
        : inbox?.checking
          ? 'checking'
          : 'unconfirmed';
  const Icon = password
    ? KeyRound
    : other
      ? ShieldAlert
      : session
        ? ShieldCheck
        : ended
          ? MonitorOff
          : ShieldQuestion;
  const name =
    known(session?.deviceName) || (session?.userAgent ? describeDevice(session.userAgent) : null);
  const ip = known(session?.ipAddress);
  const localIp =
    ip &&
    /^(?:(?:::ffff:)?(?:10|127|172\.(?:1[6-9]|2\d|3[01])|192\.168|169\.254)\.|::1$|f[cd][0-9a-f]{2}:|fe[89ab][0-9a-f]:)/i.test(
      ip
    );
  const fields = [
    [
      t('service.when'),
      date.toLocaleString(i18n.language, {
        day: 'numeric',
        month: 'short',
        year: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        timeZoneName: 'short',
      }),
    ],
    [t('service.device'), name],
    [t('service.location'), known(session?.location)],
    [t(localIp ? 'service.localIp' : 'service.ip'), ip],
  ];
  const action =
    'flex min-h-11 flex-1 items-center justify-center rounded-button px-2 py-2 text-center text-ui font-semibold';
  return (
    <article className="w-full max-w-[29rem] rounded-bubble rounded-bl-control bg-bubble-in p-4 text-ink shadow-sm">
      <div className="flex items-center gap-3">
        <span
          className={cn(
            'flex size-10 shrink-0 items-center justify-center rounded-full',
            other ? 'bg-warn-soft text-warn' : 'bg-brand-soft text-brand'
          )}
        >
          <Icon size={22} aria-hidden />
        </span>
        <div>
          <h2 className="text-body font-semibold">{t('service.' + item.kind)}</h2>
          <p className={cn('text-ui font-medium', other ? 'text-warn' : 'text-ink-2')}>
            {t('service.state.' + status)}
          </p>
        </div>
      </div>
      <dl className="my-3 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 rounded-button bg-sheet/70 px-3 py-2.5 text-ui">
        {fields.map(
          ([label, value]) =>
            value && (
              <div key={label} className="contents">
                <dt className="text-ink-2">{label}</dt>
                <dd className="min-w-0 text-right font-medium tabular-nums [overflow-wrap:anywhere]">
                  <bdi>{value}</bdi>
                </dd>
              </div>
            )
        )}
      </dl>
      <p className="text-ui leading-[1.45] text-ink">{t('service.guide.' + status)}</p>
      <div className="mt-3 flex flex-wrap gap-2">
        {other && session ? (
          <button
            className={cn(action, 'bg-danger-soft text-danger hover:layer-hover')}
            type="button"
            onClick={() => onEnd(session)}
          >
            {t('settings.sessions.endOneConfirm')}
          </button>
        ) : (
          <Link
            to={ROUTES.SETTINGS_SUBSECTION('account', 'sessions')}
            className={cn(action, 'bg-brand-soft text-brand hover:layer-hover')}
          >
            {t('service.allSessions')}
          </Link>
        )}
        {(item.kind !== 'ownLogin' || !session) && (
          <Link
            to={ROUTES.SETTINGS_SUBSECTION('account', 'password')}
            className={cn(action, 'bg-sheet text-brand hover:layer-hover')}
          >
            {t('service.changePassword')}
          </Link>
        )}
      </div>
    </article>
  );
}
