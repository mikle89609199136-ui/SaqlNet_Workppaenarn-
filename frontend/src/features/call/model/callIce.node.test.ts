import { afterEach, expect, it, vi } from 'vitest';
import { queryClient } from '@/shared/api';
import { services } from '@/services/serviceContainer';
import type { ICallRoomResponse } from '@/services/types/callApi.types';
import { getRoomIce, rememberRoomIce } from './callIce';

const servers = [{ urls: 'turns:example.org:443', username: 'test', credential: 'short' }];
const room = { success: true, room: { id: 'a' }, iceServers: servers } as ICallRoomResponse;

afterEach(() => {
  queryClient.removeQueries({ queryKey: ['call', 'roomIce'] });
  vi.restoreAllMocks();
  vi.useRealTimers();
});

it('использует настройки только для нужной комнаты и только во время дозвона', async () => {
  vi.useFakeTimers();
  const api = vi.spyOn(services.callService, 'getIceServers').mockRejectedValue(new Error('503'));
  rememberRoomIce(room);
  await expect(getRoomIce('a')).resolves.toEqual({ servers });
  expect(api).not.toHaveBeenCalled();
  await expect(getRoomIce('b')).rejects.toThrow('503');
  vi.advanceTimersByTime(90_000);
  await expect(getRoomIce('a')).rejects.toThrow('503');
});

it('удаляет старые настройки после пустого ответа', async () => {
  vi.spyOn(services.callService, 'getIceServers').mockResolvedValue({ servers: [] });
  rememberRoomIce(room);
  rememberRoomIce({ ...room, iceServers: [] });
  await expect(getRoomIce('a')).resolves.toEqual({ servers: [] });
});
