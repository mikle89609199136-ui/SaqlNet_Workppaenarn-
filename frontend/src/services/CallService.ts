import { API_ENDPOINTS, type ApiClient } from '@/shared/api';
import type {
  ICallHistoryParams,
  ICallHistoryResponse,
  ICallRoomCreateRequest,
  ICallRoomResponse,
  IIceConfiguration,
} from './types/callApi.types';

export class CallService {
  private readonly apiClient: ApiClient;

  // Комната уже содержит ICE. Храним настройки только на время дозвона и подключения.
  private roomIce?: { id: string; servers: ICallRoomResponse['iceServers']; expires: number };

  private rememberRoom(data: ICallRoomResponse): ICallRoomResponse {
    if (data?.success && data.room?.id && data.iceServers?.length) {
      this.roomIce = { id: data.room.id, servers: data.iceServers, expires: Date.now() + 90_000 };
    } else {
      this.roomIce = undefined;
    }
    return data;
  }

  constructor(apiClient: ApiClient) {
    this.apiClient = apiClient;
  }

  /** Создание новой комнаты звонка через POST /calls/rooms */
  async createRoom(request: ICallRoomCreateRequest): Promise<ICallRoomResponse> {
    const response = await this.apiClient.post<ICallRoomResponse>(API_ENDPOINTS.CALL_ROOMS, {
      chatId: request.chatId,
      type: request.type ?? 'p2p',
      title: request.title ?? '',
      callKind: request.callKind ?? 'video',
    });
    return this.rememberRoom(response.data);
  }

  /** Получение данных существующей комнаты через GET /calls/rooms/{id} */
  async getRoom(roomId: string): Promise<ICallRoomResponse> {
    const response = await this.apiClient.get<ICallRoomResponse>(API_ENDPOINTS.CALL_ROOM(roomId));
    return this.rememberRoom(response.data);
  }

  /** Получение STUN/TURN конфигурации через GET /calls/ice-servers */
  async getIceServers(roomId?: string): Promise<IIceConfiguration> {
    const cached = this.roomIce;
    if (cached && cached.id === roomId && cached.expires > Date.now()) {
      return { servers: cached.servers };
    }
    const response = await this.apiClient.get<IIceConfiguration>(API_ENDPOINTS.CALL_ICE_SERVERS);
    return response.data;
  }

  /** Получение истории звонков через GET /calls/history (#722) */
  async getCallHistory(params: ICallHistoryParams = {}): Promise<ICallHistoryResponse> {
    const queryParams: Record<string, string> = {};
    if (params.cursor) queryParams.cursor = params.cursor;
    if (params.limit != null) queryParams.limit = String(params.limit);
    if (params.kind) queryParams.kind = params.kind;
    if (params.status) queryParams.status = params.status;

    const response = await this.apiClient.get<ICallHistoryResponse>(
      API_ENDPOINTS.CALL_HISTORY,
      queryParams
    );
    return response.data;
  }
}
