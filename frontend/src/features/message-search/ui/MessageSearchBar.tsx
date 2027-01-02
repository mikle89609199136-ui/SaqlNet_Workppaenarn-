import { ChatSearchControls } from '@/shared/ui';
import { useTranslation } from 'react-i18next';
import { useMessageSearchStore } from '../model/messageSearchStore';

export function MessageSearchBar() {
  const { t } = useTranslation();
  const query = useMessageSearchStore((state) => state.query);
  const searchedQuery = useMessageSearchStore((state) => state.searchedQuery);
  const total = useMessageSearchStore((state) => state.results.length);
  const currentIndex = useMessageSearchStore((state) => state.currentIndex);
  const historyStatus = useMessageSearchStore((state) => state.historyStatus);
  const scannedCount = useMessageSearchStore((state) => state.scannedCount);
  const setQuery = useMessageSearchStore((state) => state.setQuery);
  const older = useMessageSearchStore((state) => state.older);
  const newer = useMessageSearchStore((state) => state.newer);
  const close = useMessageSearchStore((state) => state.close);

  const nothingFound = {
    loading: t('messageSearch.searching', 'Ищем…'),
    complete: t('messageSearch.nothing', 'Не найдено'),
    partial: t('messageSearch.nothingRecent', 'Нет в последних {{count}}', { count: scannedCount }),
    failed: t('messageSearch.historyFailed', 'Не удалось дочитать историю'),
  };

  const counter = total
    ? t('messageSearch.counter', '{{current}} из {{total}}', { current: currentIndex + 1, total })
    : query.trim()
      ? nothingFound[query.trim() === searchedQuery ? historyStatus : 'loading']
      : '';

  return (
    <ChatSearchControls
      query={query}
      counter={counter}
      currentIndex={currentIndex}
      total={total}
      setQuery={setQuery}
      older={older}
      newer={newer}
      close={close}
    />
  );
}
