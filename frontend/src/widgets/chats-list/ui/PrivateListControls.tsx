import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Archive, ArchiveRestore, CheckCheck, X } from 'lucide-react';
import { getChatTitle } from '@/entities/chat';
import { cn } from '@/shared/lib';
import { ConfirmDialog } from '@/shared/ui';
import type { IChatDto } from '@/types';
import type { PrivateList } from '../model/usePrivateList';

export function PrivateListDialogs({ list }: { list: PrivateList }) {
  const { t } = useTranslation();
  const [value, setValue] = useState('');
  const [error, setError] = useState(false);
  const { question, busy } = list;
  if (question) {
    const remove = question.remove;
    const action = remove ? t('deleteChat', 'Удалить чат') : t('ls.clear', 'Очистить историю');
    return (
      <ConfirmDialog
        open
        danger
        confirming={busy}
        cancelDisabled={busy}
        title={action + '?'}
        confirmLabel={action}
        onCancel={() => list.ask(null)}
        onConfirm={list.confirm}
      >
        {t(remove ? 'ls.deleteText' : 'ls.clearText', {
          defaultValue: remove
            ? 'Чат «{{name}}» исчезнет из вашего списка до нового сообщения. История удалится только у вас. Отменить это действие нельзя.'
            : 'История чата «{{name}}» удалится только у вас. Чат останется в списке на этом устройстве. Отменить это действие нельзя.',
          name: getChatTitle(question.chat, t),
        })}
      </ConfirmDialog>
    );
  }
  if (!list.creating) return null;
  const submit = () => {
    if (!list.createFolder(value)) setError(true);
  };
  return (
    <ConfirmDialog
      open
      title={t('ls.newFolder', 'Новая папка')}
      confirmLabel={t('ls.create', 'Создать')}
      onCancel={() => list.createFor('')}
      onConfirm={submit}
    >
      <label className="flex flex-col gap-2">
        {t('ls.folderName', 'Название папки')}
        <input
          className="w-full rounded-field border border-line bg-sheet-2 px-3 py-2 text-ink focus:outline-brand"
          maxLength={40}
          value={value}
          onChange={(event) => {
            setValue(event.target.value);
            setError(false);
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
              event.preventDefault();
              submit();
            }
          }}
        />
        {error && (
          <span className="text-danger" role="alert">
            {t('ls.invalidName', 'Введите непустое название, которое ещё не занято.')}
          </span>
        )}
      </label>
    </ConfirmDialog>
  );
}

export function FolderBar({ list, onChange }: { list: PrivateList; onChange: () => void }) {
  const { t } = useTranslation();
  if (!list.prefs.folders.length) return null;
  return (
    <div
      className="styled-scrollbar mx-4 mb-2 flex shrink-0 gap-1 overflow-x-auto"
      role="group"
      aria-label={t('ls.folders', 'Папки чатов')}
    >
      {['', ...list.prefs.folders.map((f) => f.name)].map((name) => {
        const active = (list.folder?.name ?? '') === name;
        return (
          <button
            key={name}
            type="button"
            aria-pressed={active}
            onClick={() => {
              list.setFolder(name);
              onChange();
            }}
            className={cn(
              'max-w-48 shrink-0 truncate rounded-pill px-3 py-1.5 text-ui font-medium',
              active ? 'bg-brand-soft text-brand' : 'text-ink-2 hover:bg-sheet-2'
            )}
          >
            {name || t('ls.all', 'Все')}
          </button>
        );
      })}
    </div>
  );
}

export function SelectionBar({
  list,
  rows,
  archived,
}: {
  list: PrivateList;
  rows: IChatDto[];
  archived: boolean;
}) {
  const { t } = useTranslation();
  const archive = archived
    ? t('unarchiveChat', 'Вернуть из архива')
    : t('archiveChat', 'Архивировать');
  const read = t('markRead', 'Отметить как прочитанное');
  return (
    <div className="flex shrink-0 items-center gap-1 px-3 py-2 text-brand">
      <button
        type="button"
        className="rounded-full p-2 hover:bg-sheet-2"
        aria-label={t('cancel', 'Отмена')}
        onClick={() => list.select([])}
      >
        <X size={20} />
      </button>
      <span className="mr-auto text-ui font-semibold">
        {t('ls.count', 'Выбрано чатов: {{count}}', { count: list.selection.length })}
      </span>
      <button
        type="button"
        disabled={list.busy}
        className="rounded-full p-2 hover:bg-sheet-2"
        title={read}
        aria-label={read}
        onClick={() => list.batch(rows, 'read')}
      >
        <CheckCheck size={20} />
      </button>
      <button
        type="button"
        disabled={list.busy}
        className="rounded-full p-2 hover:bg-sheet-2"
        title={archive}
        aria-label={archive}
        onClick={() => list.batch(rows, 'archive')}
      >
        {archived ? <ArchiveRestore size={20} /> : <Archive size={20} />}
      </button>
    </div>
  );
}
