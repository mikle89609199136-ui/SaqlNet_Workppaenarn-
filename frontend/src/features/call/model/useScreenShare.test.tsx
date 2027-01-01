import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useScreenShare } from './useScreenShare';

function video() {
  return Object.assign(new EventTarget(), {
    readyState: 'live',
    stop: vi.fn(),
  }) as unknown as MediaStreamTrack;
}

function setup(camera?: MediaStreamTrack) {
  const display = video();
  const capture = { getTracks: () => [display], getVideoTracks: () => [display] };
  const getDisplayMedia = vi.fn().mockResolvedValue(capture);
  vi.stubGlobal('navigator', { mediaDevices: { getDisplayMedia } });
  const tracks = new Set(camera ? [camera] : []);
  const outgoing = {
    getVideoTracks: () => [...tracks],
    addTrack: (track: MediaStreamTrack) => tracks.add(track),
    removeTrack: (track: MediaStreamTrack) => tracks.delete(track),
  } as unknown as MediaStream;
  const local = { getVideoTracks: () => (camera ? [camera] : []) } as MediaStream;
  const replace = vi.fn().mockResolvedValue(undefined);
  const hook = renderHook(() => useScreenShare(outgoing, local, replace));
  return { ...hook, display, capture, getDisplayMedia, outgoing, replace };
}

describe('Демонстрация экрана', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('показывает экран без системного звука и возвращает камеру после остановки в браузере', async () => {
    const camera = video();
    const { result, display, outgoing, replace, getDisplayMedia } = setup(camera);
    await act(async () => {
      await result.current.start?.();
    });
    expect(getDisplayMedia).toHaveBeenCalledWith({ video: true, audio: false });
    expect(outgoing.getVideoTracks()).toEqual([display]);
    expect(replace).toHaveBeenCalledWith('video', display);
    act(() => {
      display.dispatchEvent(new Event('ended'));
    });
    expect(result.current.sharing).toBe(false);
    expect(replace).toHaveBeenLastCalledWith('video', camera);
    expect(outgoing.getVideoTracks()).toEqual([camera]);
    expect(camera.stop).not.toHaveBeenCalled();
  });

  it('возвращает аудиозвонок без камеры', async () => {
    const { result, display, replace } = setup();
    await act(async () => {
      await result.current.start?.();
    });
    act(() => result.current.stop());
    expect(display.stop).toHaveBeenCalledOnce();
    expect(replace).toHaveBeenLastCalledWith('video', null);
  });

  it('не передаёт экран при отмене выбора и освобождает его при ошибке WebRTC', async () => {
    const { result, display, getDisplayMedia, replace } = setup();
    getDisplayMedia.mockRejectedValueOnce(new DOMException('Cancel', 'NotAllowedError'));
    await act(async () => {
      await result.current.start?.();
    });
    expect(result.current.failed).toBe(false);
    expect(replace).not.toHaveBeenCalled();
    replace.mockRejectedValueOnce(new Error('replace failed'));
    await act(async () => {
      await result.current.start?.();
    });
    expect(result.current.failed).toBe(true);
    expect(display.stop).toHaveBeenCalledOnce();
  });

  it('освобождает захват при завершении разговора', async () => {
    const { result, display, unmount } = setup();
    await act(async () => {
      await result.current.start?.();
    });
    unmount();
    expect(display.stop).toHaveBeenCalledOnce();
  });

  it('закрывает запоздавший захват, если звонок уже завершён', async () => {
    const { result, display, replace, unmount } = setup();
    await act(async () => {
      const pending = result.current.start?.();
      unmount();
      await pending;
    });
    expect(display.stop).toHaveBeenCalledOnce();
    expect(replace).not.toHaveBeenCalled();
  });
});
