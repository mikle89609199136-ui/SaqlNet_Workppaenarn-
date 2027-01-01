import { useEffect, useRef, useState } from 'react';
import type { usePeerConnection } from './usePeerConnection';

export function useScreenShare(
  sendStream: MediaStream | null,
  cameraStream: MediaStream | null,
  replaceTrack: ReturnType<typeof usePeerConnection>['replaceTrack']
) {
  const [sharing, setSharing] = useState(false);
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);
  const current = useRef<AbortController | null>(null);

  useEffect(() => {
    return () => {
      const session = current.current;
      current.current = null;
      session?.abort();
    };
  }, [sendStream]);

  function stop() {
    current.current?.abort();
    current.current = null;
  }

  async function start() {
    if (!sendStream || current.current) return;
    const session = new AbortController();
    current.current = session;
    session.signal.addEventListener(
      'abort',
      () => {
        setSharing(false);
        setPending(false);
      },
      { once: true }
    );
    setFailed(false);
    setPending(true);
    try {
      const capture = await navigator.mediaDevices.getDisplayMedia({ video: true, audio: false });
      const release = () => capture.getTracks().forEach((track) => track.stop());
      if (session.signal.aborted) {
        release();
        return;
      }
      const screen = capture.getVideoTracks()[0];
      if (!screen || screen.readyState === 'ended') {
        release();
        throw new Error('No active display track');
      }

      // Сохраняем идентификатор потока микрофона и актуальную дорожку для переподключения.
      session.signal.addEventListener(
        'abort',
        () => {
          screen.removeEventListener('ended', stop);
          release();
          sendStream.removeTrack(screen);
          if (current.current !== session) return;
          const camera =
            cameraStream?.getVideoTracks().find((t) => t.readyState === 'live') ?? null;
          if (camera) sendStream.addTrack(camera);
          void replaceTrack('video', camera)?.catch(() => setFailed(true));
        },
        { once: true }
      );
      screen.addEventListener('ended', stop);
      sendStream.getVideoTracks().forEach((track) => sendStream.removeTrack(track));
      sendStream.addTrack(screen);
      setSharing(true);
      await replaceTrack('video', screen);
    } catch (error) {
      if (!session.signal.aborted) {
        stop();
        if (!(
          error instanceof DOMException && ['NotAllowedError', 'AbortError'].includes(error.name)
        )) {
          setFailed(true);
        }
      }
    } finally {
      if (current.current === session) setPending(false);
    }
  }

  const supported =
    typeof navigator !== 'undefined' &&
    typeof navigator.mediaDevices?.getDisplayMedia === 'function';
  return { sharing, pending, failed, stop, start: supported && sendStream ? start : undefined };
}
