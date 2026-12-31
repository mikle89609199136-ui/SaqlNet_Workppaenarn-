import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { createStore, useStore } from 'zustand';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  addNotices,
  inboxKey,
  loginNotices,
  readInbox,
  saveInbox,
  sessionsQuery,
  type Notice,
} from '@/entities/user';
import type { IApiError } from '@/shared/api';
import { showToast } from '@/shared/ui';
import { useMatch } from 'react-router-dom';
import { ROUTES } from '@/shared/config/routes';
import type { IRemoteVersion } from '@/shared/lib';
import {
  changeNotices,
  readPrefs,
  prefsKey,
  type NoticeAction,
  type ServicePrefs,
} from './menuActions';
import { ServiceContext } from './context';
import { announcements, fetchAnnouncements } from './announcements';

interface Props {
  owner: string;
  remote: IRemoteVersion | null;
  children: ReactNode;
}

export function ServiceInboxProvider({ owner, remote, children }: Props) {
  const { t } = useTranslation();
  const [store] = useState(() => createStore<Notice[]>(() => readInbox(owner)));
  const rows = useStore(store);
  const [prefs, setPrefsState] = useState(() => readPrefs(owner));
  const open = !!useMatch(ROUTES.SERVICE);
  const {
    data: sessions,
    isError,
    failureReason,
    isFetching,
    isPaused,
    isFetchedAfterMount,
    refetch,
  } = useQuery({
    ...sessionsQuery(),
    enabled: !!owner,
    refetchInterval: 30000,
    retry: 1,
    retryDelay: (_, error) => {
      const apiError = error as IApiError;
      if (apiError.status !== 429) return 1000;
      const seconds = Number(apiError.headers?.get('Retry-After'));
      return Number.isFinite(seconds) && seconds > 0 ? Math.min(seconds * 1000, 2147483647) : 30000;
    },
  });
  const { data: feed, dataUpdatedAt } = useQuery({
    queryKey: ['service-notices'],
    queryFn: fetchAnnouncements,
    enabled: !!owner,
    staleTime: 60000,
    refetchInterval: 300000,
    retry: 1,
  });

  useEffect(() => {
    if (!owner) return;
    const sync = (event: StorageEvent) => {
      if (event.key === prefsKey(owner)) setPrefsState(readPrefs(owner));
      if (event.key === inboxKey(owner) && event.newValue) store.setState(readInbox(owner), true);
    };
    window.addEventListener('storage', sync);
    return () => window.removeEventListener('storage', sync);
  }, [owner, store]);

  useEffect(() => {
    if (!owner) return;
    const now = Date.now();
    const incoming = loginNotices(isFetchedAfterMount && !isError ? (sessions ?? []) : []);
    if (remote)
      incoming.push({
        kind: 'update',
        at: now,
        read: false,
        build: remote.build,
        version: remote.version,
      });
    if (feed) incoming.push(...announcements(feed, now));
    const previous = store.getState();
    const next = addNotices(previous, incoming);
    if (next !== previous) {
      if (
        !open &&
        !prefs.muted &&
        next.some(
          (n) =>
            n.kind === 'login' &&
            n.at >= previous.find((p) => p.kind === 'welcome')!.at &&
            !previous.some((p) => (p.kind === 'login' || p.kind === 'ownLogin') && p.at === n.at)
        )
      ) {
        showToast('warning', t('service.loginAlert', 'CraneApp · Новый вход в аккаунт'));
      }
      store.setState(next, true);
    }
    saveInbox(owner, next);
  }, [
    store,
    owner,
    sessions,
    remote,
    feed,
    dataUpdatedAt,
    t,
    open,
    isFetchedAfterMount,
    isError,
    prefs.muted,
  ]);

  const waiting = isFetching && (failureReason as IApiError | null)?.status === 429;
  const inbox = useMemo(() => {
    const change = (action: NoticeAction) => {
      const next = changeNotices(store.getState(), action);
      store.setState(next, true);
      saveInbox(owner, next);
    };
    return {
      rows: rows.filter((n) => !n.hidden),
      change,
      prefs,
      setPrefs: (patch: Partial<ServicePrefs>) => {
        const next = { ...prefs, ...patch };
        if (next.archived) next.pinned = false;
        setPrefsState(next);
        try {
          localStorage.setItem(prefsKey(owner), JSON.stringify(next));
        } catch {
          /* До закрытия вкладки. */
        }
      },
      sessions: isFetchedAfterMount && !isError && !isPaused && !waiting ? sessions : undefined,
      waiting,
      failed: isError || isPaused,
      checking: isFetching,
      retry: () => void refetch(),
      markRead: () => change({ type: 'read' }),
    };
  }, [
    rows,
    prefs,
    sessions,
    isError,
    isPaused,
    isFetching,
    isFetchedAfterMount,
    refetch,
    store,
    owner,
    waiting,
  ]);

  return <ServiceContext.Provider value={owner ? inbox : null}>{children}</ServiceContext.Provider>;
}
