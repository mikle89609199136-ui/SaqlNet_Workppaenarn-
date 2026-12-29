import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { X, Reply } from 'lucide-react';
import { ROUTES } from '@/shared/config/routes';

export function NoticeReply({ title, close }: { title: string; close: () => void }) {
  const { t } = useTranslation();
  const [question, setQuestion] = useState<'login' | 'password' | 'security'>();
  return (
    <section
      aria-label={t('messageActions.reply')}
      className="styled-scrollbar max-h-[45dvh] shrink-0 overflow-y-auto border-t border-divider bg-sheet px-4 py-3"
    >
      <div className="flex items-center gap-2 text-brand">
        <Reply aria-hidden size={18} />
        <div className="min-w-0 flex-1">
          <p className="text-meta font-semibold">{t('service.quickReply')}</p>
          <p className="truncate text-ui text-ink-2">{title}</p>
        </div>
        <button type="button" aria-label={t('cancelReply')} className="p-2" onClick={close}>
          <X size={18} />
        </button>
      </div>
      <div className="mt-2 flex flex-wrap gap-2">
        {(['login', 'password', 'security'] as const).map((q) => (
          <button
            type="button"
            key={q}
            aria-pressed={question === q}
            onClick={() => setQuestion(q)}
            className="rounded-bubble bg-brand-soft px-3 py-2 text-ui text-brand aria-pressed:bg-brand-fill aria-pressed:text-on-brand"
          >
            {t('service.ask.' + q)}
          </button>
        ))}
      </div>
      {question && (
        <div role="status" className="mt-2 rounded-bubble bg-bubble-in p-3 text-ui text-ink">
          <b className="text-brand">CraneApp</b>
          <p className="my-1">{t('service.answer.' + question)}</p>
          <Link
            to={ROUTES.SETTINGS_SUBSECTION(
              'account',
              question === 'password' ? 'password' : 'sessions'
            )}
            className="font-semibold text-brand"
          >
            {t(question === 'password' ? 'service.changePassword' : 'service.allSessions')}
          </Link>
        </div>
      )}
    </section>
  );
}
