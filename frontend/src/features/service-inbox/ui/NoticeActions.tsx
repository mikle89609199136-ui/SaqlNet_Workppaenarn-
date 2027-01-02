import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import {
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Copy,
  Forward,
  Pin,
  PinOff,
  Reply,
  Trash2,
} from 'lucide-react';
import { noticeKey, type Notice } from '@/entities/user';
import { ContextMenu, NotoEmoji, useContextMenu } from '@/shared/ui';
import { cn } from '@/shared/lib';
import { useServiceInbox } from '../model/context';
import { reactions, type Command } from '../model/menuActions';
interface Props {
  item: Notice;
  choosing: boolean;
  selected: boolean;
  run: (command: Command) => void;
  children: ReactNode;
}

export function NoticeActions({ item, choosing, selected, run, children }: Props) {
  const { t } = useTranslation();
  const inbox = useServiceInbox();
  const { contextMenu, handleContextMenu, closeContextMenu, openerRef } = useContextMenu();
  const [more, setMore] = useState(false);
  const key = noticeKey(item);
  const perform = (command: Command) => () => {
    closeContextMenu();
    run(command);
  };
  const react = (emoji: string) => {
    inbox?.change({ type: 'react', key, emoji });
    closeContextMenu();
  };
  const actionClass = 'min-h-10.5 gap-4 px-3 text-body';
  const PinIcon = item.pinned ? PinOff : Pin;

  return (
    <div
      tabIndex={0}
      aria-haspopup="menu"
      aria-expanded={!!contextMenu?.open}
      className={cn(
        'relative w-fit max-w-full rounded-bubble focus-visible:outline-2 focus-visible:outline-brand',
        selected && 'ring-2 ring-brand',
        contextMenu?.open && 'ring-2 ring-brand/40'
      )}
      onContextMenu={(e) => {
        setMore(false);
        handleContextMenu(e);
      }}
      onKeyDown={(e) => {
        if (e.currentTarget !== e.target) return;
        if (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) {
          e.preventDefault();
          const rect = e.currentTarget.getBoundingClientRect();
          e.currentTarget.dispatchEvent(
            new MouseEvent('contextmenu', {
              bubbles: true,
              cancelable: true,
              clientX: rect.left + 24,
              clientY: rect.top + 16,
            })
          );
        }
      }}
    >
      <div inert={choosing}>{children}</div>
      {item.reaction && (
        <button
          className="mt-1 flex items-center gap-1 rounded-full bg-brand-soft px-2 py-1 text-meta text-brand"
          type="button"
          aria-label={t('service.removeReaction', { emoji: item.reaction })}
          onClick={() => react(item.reaction!)}
        >
          <NotoEmoji emoji={item.reaction} size={19} />1
        </button>
      )}
      {choosing && (
        <button
          className="absolute inset-0 rounded-bubble hover:layer-hover"
          type="button"
          aria-label={t(selected ? 'uncheckMessage' : 'checkMessage')}
          aria-pressed={selected}
          onClick={() => run('select')}
        >
          <CheckCircle2
            size={22}
            className={cn(
              'absolute top-2 right-2 rounded-full bg-sheet text-ink-3',
              selected && 'bg-brand-fill text-on-brand'
            )}
          />
        </button>
      )}
      {contextMenu?.open && (
        <ContextMenu
          key={more ? 'more' : 'quick'}
          open
          x={contextMenu.x}
          y={contextMenu.y}
          onClose={closeContextMenu}
          returnFocusRef={openerRef}
          aria-label={t('messageActions.title')}
          className="w-[min(320px,calc(100vw-16px))] min-w-0 max-h-[calc(100dvh-16px)] gap-2 rounded-none border-none bg-transparent p-0 shadow-none"
        >
          <div
            role="group"
            aria-label={t('messageActions.reactions')}
            className="grid shrink-0 grid-cols-8 items-center justify-items-center gap-y-1 rounded-[24px] border border-divider bg-menu p-1.5 shadow-lg"
          >
            {reactions.slice(0, more ? reactions.length : 7).map((emoji) => (
              <button
                type="button"
                role="menuitem"
                key={emoji}
                aria-label={emoji}
                aria-pressed={item.reaction === emoji}
                onClick={() => react(emoji)}
                className="flex size-8.5 items-center justify-center rounded-full transition-transform hover:scale-115 focus-visible:outline-2 focus-visible:outline-brand aria-pressed:bg-brand-soft"
              >
                <NotoEmoji emoji={emoji} size={27} />
              </button>
            ))}
            <button
              type="button"
              role="menuitem"
              aria-expanded={more}
              aria-label={t('service.moreReactions')}
              onClick={() => setMore(!more)}
              className="flex size-7 items-center justify-center rounded-full bg-sheet-2 text-ink-2 hover:layer-hover focus-visible:outline-2 focus-visible:outline-brand"
            >
              {more ? <ChevronUp size={18} /> : <ChevronDown size={18} />}
            </button>
          </div>
          <div className="mx-auto flex w-[min(238px,100%)] shrink-0 flex-col rounded-bubble border border-divider bg-menu p-1.5 shadow-[var(--shadow-menu)]">
            {!choosing && (
              <>
                <ContextMenu.Item
                  className={actionClass}
                  icon={<Reply />}
                  onClick={perform('reply')}
                >
                  {t('messageActions.reply')}
                </ContextMenu.Item>
                <ContextMenu.Item
                  className={actionClass}
                  icon={<PinIcon />}
                  onClick={() => {
                    inbox?.change({ type: 'pin', key });
                    closeContextMenu();
                  }}
                >
                  {t(item.pinned ? 'messageActions.unpin' : 'messageActions.pin')}
                </ContextMenu.Item>
              </>
            )}
            <ContextMenu.Item className={actionClass} icon={<Copy />} onClick={perform('copy')}>
              {t('service.copyText')}
            </ContextMenu.Item>
            <ContextMenu.Item
              className={actionClass}
              icon={<Forward />}
              onClick={perform('forward')}
            >
              {t('messageActions.forward')}
            </ContextMenu.Item>
            <ContextMenu.Item className={actionClass} icon={<Trash2 />} onClick={perform('delete')}>
              {t('messageActions.delete')}
            </ContextMenu.Item>
            <ContextMenu.Item
              className={actionClass}
              icon={<CheckCircle2 />}
              onClick={perform('select')}
            >
              {t(selected ? 'uncheckMessage' : 'checkMessage')}
            </ContextMenu.Item>
          </div>
        </ContextMenu>
      )}
    </div>
  );
}
