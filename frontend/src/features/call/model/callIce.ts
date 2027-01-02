import { queryClient } from '@/shared/api';
import type { ICallRoomResponse, IIceConfiguration } from '@/services/types/callApi.types';
import { services } from '@/services/serviceContainer';

const roomIceKey = (roomId: string) => ['call', 'roomIce', roomId] as const;
const lifetime = 90_000;
queryClient.setQueryDefaults(['call', 'roomIce'], { gcTime: lifetime });

// Повторный запрос нужен только после дозвона или при отсутствии настроек в комнате.
export function rememberRoomIce(response: ICallRoomResponse) {
  if (!response?.room?.id) return;
  const queryKey = roomIceKey(response.room.id);
  if (response.success && response.iceServers?.length) {
    queryClient.setQueryData<IIceConfiguration>(queryKey, { servers: response.iceServers });
  } else {
    queryClient.removeQueries({ queryKey, exact: true });
  }
}

export function getRoomIce(roomId: string): Promise<IIceConfiguration> {
  const cached = queryClient.getQueryState<IIceConfiguration>(roomIceKey(roomId));
  if (cached?.data && Date.now() - cached.dataUpdatedAt < lifetime)
    return Promise.resolve(cached.data);
  return services.callService.getIceServers();
}
