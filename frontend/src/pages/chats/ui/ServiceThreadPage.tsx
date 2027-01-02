import { useState } from 'react';
import { ForwardChatMessagesModal } from '@/features/forward-messages';
import { useTranslation } from 'react-i18next';
import { clearAuthSession } from '@/features/auth';
import { ServiceThread, useServiceInbox } from '@/features/service-inbox';
import { useSessionActions } from '@/features/session-management';
import { ConfirmDialog } from '@/shared/ui';
import { describeDevice } from '@/shared/lib';

export function ServiceThreadPage() {
  const { t, i18n } = useTranslation();
  const inbox = useServiceInbox();
  const actions = useSessionActions(clearAuthSession);
  const [draftText, setDraftText] = useState('');
  const target = actions.asked?.kind === 'one' ? actions.asked.target : null;
  const active =
    target && inbox?.sessions?.some((s) => s.id === target.id && s.isCurrent === false);
  return (
    <>
      {draftText && (
        <ForwardChatMessagesModal draftText={draftText} onClose={() => setDraftText('')} />
      )}
      <ServiceThread
        onForward={setDraftText}
        onEnd={(session) => actions.ask({ kind: 'one', target: session })}
        problem={actions.notice && t('service.action.' + actions.notice)}
        dismiss={actions.clearNotice}
      />
      <ConfirmDialog
        open={!!target && (!!active || actions.busy)}
        title={t('settings.sessions.oneTitle', {
          name: target?.deviceName || describeDevice(target?.userAgent || ''),
        })}
        confirmLabel={t('settings.sessions.endOneConfirm')}
        danger
        confirming={actions.busy}
        cancelDisabled={actions.busy}
        onCancel={actions.cancel}
        onConfirm={() => {
          if (active) actions.confirm();
        }}
      >
        {target && new Date(target.createdAt).toLocaleString(i18n.language)}.{' '}
        {t('settings.sessions.oneText')}
      </ConfirmDialog>
    </>
  );
}
