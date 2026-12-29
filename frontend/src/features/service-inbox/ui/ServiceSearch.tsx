import { useEffect, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { ChatSearchControls } from '@/shared/ui';

interface Props {
  log: RefObject<HTMLDivElement | null>;
  close: () => void;
}

export function ServiceSearch({ log, close }: Props) {
  const { t } = useTranslation();
  const [query, setQuery] = useState('');
  const [index, setIndex] = useState(0);
  const [results, setResults] = useState<string[]>([]);

  // Ищем только по показанному тексту, включая переводы и сведения об
  // активных сеансах. В локальное хранилище и на сервер запрос не попадает.
  useEffect(() => {
    const node = log.current;
    if (!node) return;
    const term = query.trim().toLocaleLowerCase();
    const update = () => {
      const next = term
        ? Array.from(node.querySelectorAll<HTMLElement>('article'))
            .filter((el) =>
              (el.innerText ?? el.textContent ?? '').toLocaleLowerCase().includes(term)
            )
            .map((el) => el.closest<HTMLElement>('[data-notice]')?.dataset.notice ?? '')
            .reverse()
        : [];
      setResults(next);
      setIndex((n) => Math.max(0, Math.min(n, next.length - 1)));
    };
    update();
    const observer = new MutationObserver(update);
    observer.observe(node, { subtree: true, characterData: true, childList: true });
    return () => observer.disconnect();
  }, [log, query]);

  const selected = results[index];
  useEffect(() => {
    if (!selected) return;
    const node = Array.from(log.current?.querySelectorAll<HTMLElement>('[data-notice]') ?? [])
      .find((el) => el.dataset.notice === selected)
      ?.querySelector('article');
    if (!node) return;
    node.dataset.match = 'true';
    node.scrollIntoView?.({ block: 'center' });
    return () => {
      delete node.dataset.match;
    };
  }, [selected, log]);

  const total = results.length;
  const counter = total
    ? t('messageSearch.counter', { current: index + 1, total })
    : query.trim()
      ? t('messageSearch.nothing')
      : '';
  return (
    <ChatSearchControls
      query={query}
      setQuery={(text) => {
        setQuery(text);
        setIndex(0);
      }}
      counter={counter}
      currentIndex={index}
      total={total}
      older={() => setIndex((n) => Math.max(0, Math.min(n + 1, total - 1)))}
      newer={() => setIndex((n) => Math.max(n - 1, 0))}
      close={close}
    />
  );
}
