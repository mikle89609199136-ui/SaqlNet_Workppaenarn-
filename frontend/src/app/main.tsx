import { registerChatResolver } from '@/entities/chat';
import { registerAuthInterceptor } from '@/features/auth';
import { startCryptoAutoInit } from '@/services/serviceContainer';
import { clearLegacySessionToken } from '@/shared/api';
import { App } from './App';
import { AppErrorBoundary } from './AppErrorBoundary';
import {
  preventStrayFileDrop,
  registerServiceWorker,
  reloadOnStaleBuild,
  requestPersistentStorage,
  syncThemeColor,
} from '@/shared/lib';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

// Global Scripts
import '@/shared/i18n';

// Styles
import './styles/tailwind.css';

// Шифрование спрашивает данные чата у слоя запросов. Связь ставится до
// первого рендера: без неё первая же операция останется без ключа.
registerChatResolver();

// Реакция на 401: при истёкшей сессии объявляется событие разлогина.
// Связка настраивается здесь, чтобы транспортный слой shared/api не зависел от фич.
registerAuthInterceptor();

preventStrayFileDrop();

// ПКМ в окне приложения не вызывает меню браузера. Событие доходит до
// собственных меню чатов, сообщений и редактора, в том числе в диалогах.
document.addEventListener(
  'contextmenu',
  (event) => {
    if ('pointerType' in event && event.pointerType === 'touch') return;
    event.preventDefault();
  },
  { capture: true }
);

// PWA (#880): установка на экран «Домой»; строка состояния — цвета темы.
syncThemeColor();
void registerServiceWorker();
// Открытая вкладка после деплоя — перезагрузка вместо ошибки загрузки.
reloadOnStaleBuild();
// Ключи шифрования — в хранилище, которое браузер не чистит без спроса.
void requestPersistentStorage();

// У старых клиентов токен мог остаться в localStorage. Сервер больше не
// принимает Bearer, поэтому не читаем его и сразу удаляем при запуске.
clearLegacySessionToken();

// Ключи шифрования готовятся здесь, а не при импорте контейнера сервисов:
// импорт не должен ничего запускать.
startCryptoAutoInit();
createRoot(document.getElementById('appRoot')!).render(
  <StrictMode>
    <AppErrorBoundary>
      <App />
    </AppErrorBoundary>
  </StrictMode>
);
