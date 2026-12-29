import { createContext, useContext } from 'react';
import type { LoginSession, Notice } from '@/entities/user';

import type { NoticeAction, ServicePrefs } from './menuActions';

interface Inbox {
  prefs: ServicePrefs;
  setPrefs: (patch: Partial<ServicePrefs>) => void;
  change: (action: NoticeAction) => void;
  rows: Notice[];
  sessions?: LoginSession[];
  failed: boolean;
  checking: boolean;
  waiting: boolean;
  retry: () => void;
  markRead: () => void;
}

export const ServiceContext = createContext<Inbox | null>(null);
export const useServiceInbox = () => useContext(ServiceContext);
