import { z } from 'zod';
import type { Notice } from '@/entities/user';

// Содержимое задаёт только издатель приложения. Никаких ссылок, HTML
// или команд из переписок пользователей в служебном чате нет.
const text = z.object({
  title: z.string().trim().min(1).max(100),
  body: z.string().trim().min(1).max(3000),
});
const feed = z
  .array(
    z.object({
      id: z.string().regex(/^[a-z0-9_-]{1,64}$/),
      publishedAt: z.string().datetime(),
      ru: text,
      en: text.optional(),
    })
  )
  .max(50);

export async function fetchAnnouncements({ signal }: { signal: AbortSignal }) {
  const response = await fetch('/service-notices.json', {
    signal,
    cache: 'no-cache',
    credentials: 'omit',
    redirect: 'error',
  });
  if (!response.ok) throw new Error('Announcements unavailable');
  return feed.parse(await response.json());
}

export function announcements(data: z.infer<typeof feed>, now: number): Notice[] {
  return data
    .filter((item) => Date.parse(item.publishedAt) <= now)
    .map((item) => ({
      kind: 'announcement',
      id: item.id,
      at: Date.parse(item.publishedAt),
      read: false,
      ru: item.ru,
      en: item.en,
    }));
}
