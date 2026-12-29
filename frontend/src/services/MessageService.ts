import { API_ENDPOINTS, ApiClient } from '@/shared/api';
import { toPlayableVoiceBlob, type IVoiceMeta } from '@/shared/lib/voice';
import {
  hasMediaObjectUrl,
  mediaBlobByUrl,
  resolveMediaObjectUrl,
} from '@/entities/media/model/mediaObjectUrls';
import { resolveChat } from '@/entities/chat/model/chatResolver';
import type {
  IChatContext,
  IDeleteMessageResponse,
  IEncryptedMedia,
  ILastMessageDto,
  IMediaDisplayPatch,
  IMediaItem,
  IMessageDto,
  IUploadResponse,
  IMessagesResponse,
  IPinnedDto,
  IPinnedListResponse,
  IReactionAuthorsPage,
  IReactionsResponse,
  ISuccessResponse,
  TMediaMessageType,
  TMessagesList,
  TMessageType,
  TSharedKind,
} from '@/types';
import { MAX_MESSAGES_PER_SEND } from '@/shared/config';
import { trimRichText, type IMessageEntity } from '@/shared/lib/richText';
import { sortMessagesChronologically } from '@/shared/lib';
import type { CryptoService, IDecryptedMessage, TUndecryptableReason } from './CryptoService';

/**
 * Вложения, которые шифруются и загружаются файлом. Стикеры и GIF сюда не
 * входят: это ссылки на каталог приложения, и сервер принимает их только
 * открытыми (#593, #973). Зашифрованную копию стикера он отклонит (#1061).
 */
const ENCRYPTED_MEDIA_TYPES = new Set(['image', 'video', 'audio', 'voice', 'file']);

const UNAVAILABLE_MEDIA_REFUSAL = 'Нельзя переслать вложение, которое не открылось';

/**
 * Почему сообщение нельзя переслать; null — можно.
 *
 * Звонок сервер от клиента не принимает вовсе, а вложение без файла ушло
 * бы пустым и тоже получило бы отказ (#1061). Нерасшифрованное — по
 * признаку, а не по ведущему замку: подпись переводится, а причина нет.
 */
function forwardRefusal(message: IMessageDto): string | null {
  const { undecryptable, mediaUrl, mediaUnavailable } = message as IMessageDto & {
    undecryptable?: TUndecryptableReason;
    mediaUrl?: string | null;
    mediaUnavailable?: boolean;
  };

  if (undecryptable) return 'Нельзя переслать сообщение, которое не удалось расшифровать';
  if (message.type === 'call') return 'Нельзя переслать звонок';
  if (message.type !== 'text' && (!mediaUrl || mediaUnavailable)) {
    return UNAVAILABLE_MEDIA_REFUSAL;
  }
  return null;
}

/**
 * Файл вложения не скачался — сеть, ответ сервера или битый ответ.
 *
 * Отдельный класс, чтобы отличить этот шаг от расшифровки: раньше любой
 * сбой показывался как «ошибка расшифровки», хотя чаще всего достаточно
 * было скачать файл ещё раз (#1062).
 */
class MediaDownloadError extends Error {
  readonly status?: number;

  constructor(cause: unknown) {
    super('Encrypted media download failed', { cause });
    this.name = 'MediaDownloadError';
    const status = (cause as { status?: unknown } | null)?.status;
    if (typeof status === 'number') this.status = status;
  }
}

/** Код причины для подписи под вложением: подпись выбирает интерфейс. */
function mediaFailureReason(
  error: unknown
): NonNullable<IMediaDisplayPatch['mediaUnavailableReason']> {
  if (!(error instanceof MediaDownloadError)) return 'decryptFailed';
  // Файла нет и не будет, доступа нет — повтор не поможет.
  if (error.status === 404 || error.status === 410) return 'notFound';
  if (error.status === 403) return 'forbidden';
  return 'downloadFailed';
}

/** Одно сообщение отправки: что уходит на сервер и как показать ответ у нас. */
interface IPreparedSend {
  item: Record<string, unknown>;
  toDisplay: (sent: IMessageDto) => IMessageDto | Promise<IMessageDto>;
}

/** Загрузка в сервисе медиа — единственный адрес вложения, который скачиваем (#871). */
const OWN_MEDIA_URL =
  /^\/api\/v2\/media\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isOwnMediaUrl(url: string): boolean {
  return OWN_MEDIA_URL.test(url);
}

/** Проверяет, что медиафайл принадлежит каталогу стикеров или GIF (#593, #871, #973, #1003). */
export function isCatalogMediaUrl(url: string): boolean {
  return isOwnMediaUrl(url);
}

export class MessageService {
  private apiClient: ApiClient;
  private cryptoService: CryptoService;
  constructor(apiClient: ApiClient, cryptoService: CryptoService) {
    this.apiClient = apiClient;
    this.cryptoService = cryptoService;
  }

  /**
   * Загружает страницу истории и расшифровывает её.
   *
   * В отличие от getMessages не заглядывает во внутренний кеш и не пишет
   * в него: свежестью данных распоряжается слой запросов. Этот метод
   * останется, когда внутренние Map будут удалены.
   */
  async fetchMessagesPage(
    chatId: string,
    offset: number = 0,
    limit: number = 50,
    deferPhotos = false
  ): Promise<TMessagesList> {
    return this.fetchDecryptedPage(chatId, offset, limit, async (item, chatContext) => {
      const meta = item.metadata;
      // Только виртуальная лента умеет подгружать фотографии по мере появления.
      // Не отдаём в img адрес зашифрованного файла.
      if (
        deferPhotos &&
        item.type === 'image' &&
        meta &&
        'mediaUrl' in meta &&
        meta.mediaEncrypted &&
        meta.mediaUrl &&
        isOwnMediaUrl(meta.mediaUrl) &&
        !hasMediaObjectUrl(meta.mediaUrl)
      ) {
        const text = await this.decryptMessageText(chatId, item, chatContext);
        const message = await this.decryptReplyPreview(chatId, text, chatContext);
        return { ...message, mediaUrl: null, mediaPending: true };
      }
      return this.processMessageForDisplay(chatId, item, chatContext);
    });
  }

  /**
   * Страница истории только с текстом — для поиска по переписке (#841):
   * вложения не скачиваются и не расшифровываются.
   */
  async fetchMessageTextsPage(
    chatId: string,
    offset: number = 0,
    limit: number = 50
  ): Promise<TMessagesList> {
    return this.fetchDecryptedPage(chatId, offset, limit, (item, chatContext) =>
      this.decryptMessageText(chatId, item, chatContext)
    );
  }

  private async fetchDecryptedPage(
    chatId: string,
    offset: number,
    limit: number,
    decrypt: (item: IMessageDto, chatContext: IChatContext) => Promise<IMessageDto>
  ): Promise<TMessagesList> {
    const response = await this.apiClient.get<IMessagesResponse>(API_ENDPOINTS.MESSAGES(chatId), {
      limit,
      offset,
    });

    if (!response.data.messages) return [];

    const chatContext = await this.getChatContext(chatId, 'decryption');

    return sortMessagesChronologically<IMessageDto>(
      await Promise.all(response.data.messages.map((item) => decrypt(item, chatContext)))
    );
  }

  /**
   * Общее в переписке для профиля (#842): одна страница сообщений вида kind
   * от новых к старым, расшифрованная так же, как лента. nextCursor —
   * передать в before за следующей; нет — дальше ничего.
   */
  async fetchSharedPage(
    chatId: string,
    kind: TSharedKind,
    before?: string,
    limit: number = 24
  ): Promise<{ messages: TMessagesList; nextCursor?: string }> {
    const response = await this.apiClient.get<{ messages?: IMessageDto[]; nextCursor?: string }>(
      API_ENDPOINTS.CHAT_SHARED(chatId),
      { kind, limit, ...(before ? { before } : {}) }
    );
    const items = response.data.messages ?? [];
    if (items.length === 0) return { messages: [], nextCursor: undefined };

    const chatContext = await this.getChatContext(chatId, 'decryption');
    const messages = await Promise.all(
      items.map((item) => this.processMessageForDisplay(chatId, item, chatContext))
    );
    return { messages, nextCursor: response.data.nextCursor || undefined };
  }

  /** Сколько видимых сообщений ленты новее этого — чтобы догрузить ленту до него (#842). */
  async getMessagePosition(chatId: string, messageId: string): Promise<number> {
    const response = await this.apiClient.get<{ position: number }>(
      API_ENDPOINTS.MESSAGE_POSITION(chatId, messageId)
    );
    return response.data.position;
  }

  /** В каком чате сообщение — для перехода из «Избранного» к оригиналу (#1076). */
  async getMessageLocation(messageId: string): Promise<string> {
    const response = await this.apiClient.get<{ chatId: string }>(
      API_ENDPOINTS.MESSAGE_LOCATION(messageId)
    );
    return response.data.chatId;
  }

  /**
   * Отправка — всегда пачкой (#808): одно сообщение — пачка из одного.
   * Сервер пишет пачку одной транзакцией, в её порядке, и отвечает
   * сообщениями в том же порядке.
   */
  private async sendPrepared(chatId: string, prepared: IPreparedSend[]): Promise<IMessageDto[]> {
    if (prepared.length === 0) return [];
    if (prepared.length > MAX_MESSAGES_PER_SEND) {
      throw new Error(`Не больше ${MAX_MESSAGES_PER_SEND} сообщений за одну отправку`);
    }

    const response = await this.apiClient.post<IMessagesResponse>(
      API_ENDPOINTS.MESSAGE_SEND(chatId),
      { messages: prepared.map(({ item }) => item) }
    );

    const sent = response.data.messages;
    return Promise.all(
      prepared.map(async ({ toDisplay }, index) =>
        // Ответ сервера несёт превью цитаты зашифрованным (#1065).
        this.decryptReplyPreview(chatId, await toDisplay(sent[index]))
      )
    );
  }

  /**
   * Цитата ответа (#1065).
   *
   * Сервер кладёт в сообщение-ответ превью исходного — в шифрованном чате
   * это конверт. Оно расшифровывается тем же путём, что последнее
   * сообщение в списке чатов, и ни одним путём наружу шифрованным не
   * уходит: иначе плашка показала бы конверт. Звонок не шифруется — в нём
   * служебный JSON, текстом его не показываем.
   */
  private async decryptReplyPreview<T extends IMessageDto>(
    chatId: string,
    message: T,
    chatContext: IChatContext | null = null
  ): Promise<T> {
    const preview = message.replyPreview;
    if (!preview) return message;
    if (preview.type === 'call') return { ...message, replyPreview: { ...preview, content: '' } };

    return {
      ...message,
      replyPreview: await this.processLastMessageForDisplay(chatId, preview, chatContext),
    };
  }

  /** Текст: шифруется ключом чата, показывается у нас как есть. */
  private async prepareText(
    chatId: string,
    content: string,
    type: TMessageType,
    replyTo: string | null,
    forwardedFrom: string | null,
    chatContext: IChatContext,
    entities: IMessageEntity[] = []
  ): Promise<IPreparedSend> {
    if (typeof content !== 'string' || !content.trim()) {
      throw new Error('Message must be a string');
    }

    const plain = trimRichText({ text: content, entities });
    const sealed =
      type === 'text'
        ? await this.encryptContent(chatId, plain.text, chatContext, plain.entities)
        : { content: plain.text, entities: [] };

    return {
      item: {
        content: sealed.content,
        type,
        replyTo,
        ...(sealed.entities.length > 0 ? { entities: sealed.entities } : {}),
        ...(forwardedFrom ? { forwardedFrom } : {}),
      },
      toDisplay: (sent) => ({ ...sent, content: plain.text, entities: plain.entities }),
    };
  }

  /**
   * Файл: шифруется, загружается отдельно, в сообщение уходит ссылка на
   * загруженное. Подпись — как текст.
   */
  private async prepareMedia(
    chatId: string,
    media: Blob,
    mediaType: TMediaMessageType,
    caption: string,
    replyTo: string | null,
    forwardedFrom: string | null,
    chatContext: IChatContext,
    captionEntities: IMessageEntity[] = [],
    voice?: IVoiceMeta
  ): Promise<IPreparedSend> {
    if (!ENCRYPTED_MEDIA_TYPES.has(mediaType)) {
      throw new Error(`Unsupported media message type: ${mediaType}`);
    }

    const encryptedMedia = await this.cryptoService.encryptMedia(chatId, media);
    const uploadResponse = await this.apiClient.post<IUploadResponse>(API_ENDPOINTS.MEDIA_UPLOAD, {
      file: encryptedMedia,
      type: mediaType,
      purpose: 'message',
    });

    const plainCaption = trimRichText({ text: caption || '', entities: captionEntities });
    const trimmedCaption = plainCaption.text;
    // Голосовое без подписи — тоже конверт: в нём длительность и волна (#843).
    const sealedCaption =
      trimmedCaption || voice
        ? await this.encryptContent(
            chatId,
            trimmedCaption,
            chatContext,
            plainCaption.entities,
            voice
          )
        : { content: '', entities: [] };
    // Never copy the upload response wholesale into message metadata. Some
    // deployments return the ciphertext inside `encryption`, which makes the
    // subsequent /messages request as large as the file and trips the chat
    // service JSON limit. The media service already stores the ciphertext.
    const mediaEncryption = this.mediaMetadataFromPayload(encryptedMedia);
    const uploadedUrl = uploadResponse.data?.url;

    return {
      item: {
        content: sealedCaption.content,
        ...(sealedCaption.entities.length > 0 ? { entities: sealedCaption.entities } : {}),
        type: mediaType,
        replyTo,
        mediaUrl: uploadedUrl,
        mediaType,
        mediaEncrypted: true,
        mediaEncryption,
        isEncrypted: Boolean(sealedCaption.content),
        ...(forwardedFrom ? { forwardedFrom } : {}),
      },
      toDisplay: async (sent) => {
        // Тот же реестр, что и при показе: когда лента перезапросится, для
        // этого файла вернётся уже готовый адрес, а не вторая копия.
        const canRegister =
          Boolean(uploadedUrl) &&
          typeof URL !== 'undefined' &&
          typeof URL.createObjectURL === 'function';
        const localUrl =
          canRegister && uploadedUrl
            ? await resolveMediaObjectUrl(uploadedUrl, async () => {
                if (mediaType === 'image') return media;
                const blob = await this.cryptoService.decryptMedia(chatId, encryptedMedia);
                return mediaType === 'voice' ? toPlayableVoiceBlob(blob) : blob;
              })
            : uploadedUrl;

        return {
          ...sent,
          content: trimmedCaption,
          entities: plainCaption.entities,
          ...(voice ? { voice } : {}),
          mediaUrl: localUrl,
          mediaEncrypted: true,
          mediaEncryption,
        } as IMessageDto;
      },
    };
  }

  async sendMessage(
    chatId: string,
    content: string,
    type: TMessageType = 'text',
    replyTo: string | null = null,
    entities: IMessageEntity[] = []
  ): Promise<IMessageDto> {
    const chatContext = await this.getChatContext(chatId, 'encryption');
    const prepared = await this.prepareText(
      chatId,
      content,
      type,
      replyTo,
      null,
      chatContext,
      entities
    );
    const [message] = await this.sendPrepared(chatId, [prepared]);

    return message;
  }

  async sendMediaMessage(
    chatId: string,
    media: Blob,
    mediaType: TMediaMessageType,
    caption: string = '',
    replyTo: string | null = null,
    captionEntities: IMessageEntity[] = [],
    voice?: IVoiceMeta
  ): Promise<IMediaItem> {
    const chatContext = await this.getChatContext(chatId, 'media encryption');
    const prepared = await this.prepareMedia(
      chatId,
      media,
      mediaType,
      caption,
      replyTo,
      null,
      chatContext,
      captionEntities,
      voice
    );
    const [message] = await this.sendPrepared(chatId, [prepared]);

    return message as IMediaItem;
  }

  async sendSticker(
    chatId: string,
    mediaUrl: string,
    replyTo: string | null = null
  ): Promise<IMessageDto> {
    return this.sendCatalogMedia(chatId, mediaUrl, 'sticker', replyTo);
  }

  async sendGif(
    chatId: string,
    mediaUrl: string,
    replyTo: string | null = null
  ): Promise<IMessageDto> {
    return this.sendCatalogMedia(chatId, mediaUrl, 'gif', replyTo);
  }

  async sendCatalogMedia(
    chatId: string,
    mediaUrl: string,
    type: 'sticker' | 'gif',
    replyTo: string | null = null
  ): Promise<IMessageDto> {
    const [message] = await this.sendPrepared(chatId, [
      this.prepareCatalogMedia(mediaUrl, type, replyTo, null),
    ]);
    return message;
  }

  /** Стикер или GIF: ссылка на каталог, ничего не шифруется и не загружается. */
  private prepareCatalogMedia(
    mediaUrl: string,
    type: 'sticker' | 'gif',
    replyTo: string | null,
    forwardedFrom: string | null
  ): IPreparedSend {
    return {
      item: {
        content: '',
        type,
        replyTo,
        mediaUrl,
        mediaType: type,
        mediaEncrypted: false,
        ...(forwardedFrom ? { forwardedFrom } : {}),
      },
      toDisplay: (sent) =>
        ({
          ...sent,
          content: '',
          type,
          mediaUrl,
          mediaType: type,
          mediaEncrypted: false,
          mediaUnavailable: false,
        }) as IMessageDto,
    };
  }

  async processMessageForDisplay(
    chatId: string,
    item: IMessageDto,
    chatContext: IChatContext | null = null
  ) {
    const context = chatContext || (await this.getChatContext(chatId, 'display'));
    const decrypted = await this.decryptMessageText(chatId, item, context);
    const mediaPatch = await this.resolveMediaForDisplay(chatId, item);
    return this.decryptReplyPreview(chatId, { ...decrypted, ...mediaPatch }, context);
  }

  private async decryptMessageText(
    chatId: string,
    item: IMessageDto,
    context: IChatContext
  ): Promise<IMessageDto> {
    let content = item.content;
    // В каналах форматирование приходит открытым полем, в шифрованных чатах —
    // из конверта: серверное поле там всегда пустое.
    let entities = item.entities ?? [];
    let senderVerified: boolean | undefined;
    let voice: IVoiceMeta | undefined;
    /* Причина, по которой сообщение не прочиталось, едет вместе с ним:
       подпись подставит тот, кто рисует, — он знает язык. */
    let undecryptable: TUndecryptableReason | undefined;

    if (content) {
      const decrypted = await this.decryptContent(chatId, content, context, item.senderId);
      content = decrypted.text;
      if (decrypted.entities) entities = decrypted.entities;
      senderVerified = decrypted.senderVerified;
      undecryptable = decrypted.undecryptable;
      // Только у голосового: у прочих метаданные из конверта не нужны.
      if (item.type === 'voice') voice = decrypted.voice;
    }

    return {
      ...item,
      content,
      entities,
      senderVerified,
      undecryptable,
      ...(voice ? { voice } : {}),
    };
  }

  async processPinnedMessageForDisplay(
    chatId: string,
    message: IPinnedDto,
    chatContext: IChatContext | null = null
  ): Promise<IPinnedDto> {
    const context = chatContext || (await this.getChatContext(chatId, 'display'));

    let content = message.message.content;
    let entities = message.message.entities ?? [];
    if (content) {
      const decrypted = await this.decryptContent(
        chatId,
        content,
        context,
        message.message.senderId
      );
      content = decrypted.text;
      if (decrypted.entities) entities = decrypted.entities;
    }

    const mediaPatch = await this.resolveMediaForDisplay(chatId, message.message);

    return {
      ...message,
      message: { ...message.message, content, entities, ...mediaPatch },
    };
  }

  async processLastMessageForDisplay(
    chatId: string,
    message: ILastMessageDto,
    chatContext: IChatContext | null = null
  ): Promise<ILastMessageDto> {
    const context = chatContext || (await this.getChatContext(chatId, 'display'));

    let content = message.content;
    let undecryptable: TUndecryptableReason | undefined;
    let entities = message.entities;

    if (content) {
      const decrypted = await this.decryptContent(chatId, content, context, message.senderId);
      content = decrypted.text;
      undecryptable = decrypted.undecryptable;
      if (decrypted.entities) entities = decrypted.entities;
    }

    return { ...message, content, undecryptable, ...(entities ? { entities } : {}) };
  }

  /**
   * Тип чата — всё, что шифрованию нужно знать о чате.
   *
   * Ключей здесь больше нет: они не привязаны к собеседнику, а живут у
   * самого чата. Осталась одна развилка — каналы не шифруются.
   */
  async getChatContext(chatId: string, purpose: string): Promise<IChatContext> {
    try {
      const chat = await resolveChat(chatId);
      return { type: chat?.type || 'private' };
    } catch (e) {
      console.warn(`Не удалось получить чат для ${purpose}`, e);
      return { type: 'private' };
    }
  }

  private isEncrypted(chatContext: IChatContext): boolean {
    return chatContext.type !== 'channel';
  }

  /**
   * Что уходит на сервер: содержимое и открытое форматирование. В
   * шифрованных чатах форматирование едет внутри конверта (v3), и открытое
   * поле пустое; в каналах текст не шифруется, и форматирование открытое.
   */
  async encryptContent(
    chatId: string,
    content: string,
    chatContext: IChatContext,
    entities: IMessageEntity[] = [],
    voice?: IVoiceMeta
  ): Promise<{ content: string; entities: IMessageEntity[] }> {
    /* Метаданные голосового — только внутри шифровки (#843): в открытом
       чате их нет вовсе, открыто их не отправляем. */
    if (!this.isEncrypted(chatContext)) return { content, entities };
    if (!content && !voice) return { content, entities };

    return {
      content: await this.cryptoService.encryptMessage(chatId, content, entities, voice),
      entities: [],
    };
  }

  async decryptContent(
    chatId: string,
    content: string,
    chatContext: IChatContext,
    senderId: string | null = null
  ): Promise<IDecryptedMessage> {
    if (!content || !this.isEncrypted(chatContext)) return { text: content };

    return this.cryptoService.decryptMessage(chatId, content, senderId ?? '');
  }

  async resolveMediaForDisplay(chatId: string, item: IMessageDto) {
    const metadata = item.metadata;

    const mediaUrl =
      (metadata && 'mediaUrl' in metadata ? metadata.mediaUrl : null) ||
      ((item as unknown as { mediaUrl?: string }).mediaUrl ?? null);

    if (!mediaUrl) return {};

    // Стикеры и GIF не шифруются сквозным шифрованием файлов и берутся из каталога приложения (#593, #871, #973)
    if (item.type === 'sticker' || item.type === 'gif') {
      if (!isCatalogMediaUrl(mediaUrl)) {
        return {
          mediaUrl: null,
          mediaEncrypted: false,
          mediaUnavailable: true,
          mediaUnavailableReason: 'foreign',
        };
      }
      return {
        mediaUrl,
        mediaOriginalUrl: mediaUrl,
        mediaEncrypted: false,
        mediaUnavailable: false,
      };
    }

    if (!metadata || !('mediaUrl' in metadata)) {
      return {};
    }

    /* Скачиваем только загрузки сервиса медиа (#871). Любой другой адрес —
       чужой сервер или другой маршрут API — не трогаем: запрос ушёл бы
       теми же средствами, что и запросы к API. */
    if (!isOwnMediaUrl(mediaUrl)) {
      return {
        mediaUrl: null,
        mediaEncrypted: Boolean(metadata.mediaEncrypted),
        mediaUnavailable: true,
        mediaUnavailableReason: 'foreign',
      };
    }

    const mediaEncrypted = metadata.mediaEncrypted ?? false;
    if (!mediaEncrypted) {
      if (!ENCRYPTED_MEDIA_TYPES.has(item.type)) return {};
      return {
        mediaUrl: null,
        mediaEncrypted: false,
        mediaUnavailable: true,
        mediaUnavailableReason: 'unencrypted',
      };
    }

    try {
      // Адрес берётся из реестра: тот же файл в ленте, в закреплённых и
      // после каждого перезапроса истории получает один и тот же адрес,
      // а не новую копию в памяти.
      const objectUrl =
        typeof URL !== 'undefined' && typeof URL.createObjectURL === 'function'
          ? await resolveMediaObjectUrl(mediaUrl, async () => {
              const response = await this.apiClient
                .get<IEncryptedMedia>(mediaUrl)
                .catch((error: unknown) => {
                  throw new MediaDownloadError(error);
                });
              const blob = await this.cryptoService.decryptMedia(chatId, response.data);
              // Голосовое, которое браузер сам не проиграет, — перекодируется (#843).
              return item.type === 'voice' ? toPlayableVoiceBlob(blob) : blob;
            })
          : mediaUrl;

      return {
        mediaUrl: objectUrl,
        mediaOriginalUrl: mediaUrl,
        mediaEncrypted: true,
        mediaEncryption: metadata.mediaEncryption ?? null,
        mediaUnavailable: false,
      };
    } catch (error) {
      // Неудача в реестре не запоминается: следующий вызов — «Повторить»
      // или перезапрос ленты — скачает файл заново.
      const reason = mediaFailureReason(error);
      console.warn(
        reason === 'decryptFailed'
          ? 'Encrypted media decrypt failed:'
          : 'Encrypted media download failed:',
        error
      );
      return {
        mediaUrl: null,
        mediaOriginalUrl: mediaUrl,
        mediaEncrypted: true,
        mediaEncryption: metadata.mediaEncryption ?? null,
        mediaUnavailable: true,
        mediaUnavailableReason: reason,
      };
    }
  }

  mediaMetadataFromPayload(payload: IEncryptedMedia): Omit<IEncryptedMedia, 'ciphertext'> {
    const { ciphertext: _ciphertext, ...metadata } = payload;
    return metadata;
  }

  async editMessage(
    messageId: string,
    chatId: string,
    content: string,
    entities: IMessageEntity[] = []
  ) {
    if (typeof content !== 'string' || !content.trim()) {
      throw new Error('Message must be a string');
    }

    const plain = trimRichText({ text: content, entities });
    const chatContext = await this.getChatContext(chatId, 'encryption');
    const sealed = await this.encryptContent(chatId, plain.text, chatContext, plain.entities);

    // Правка заменяет форматирование целиком: прежние диапазоны к новому
    // тексту не относятся.
    const response = await this.apiClient.put<IMessageDto>(API_ENDPOINTS.MESSAGE_BY_ID(messageId), {
      content: sealed.content,
      entities: sealed.entities,
    });
    // Как в sendMessage: на сервер уходит шифртекст, в интерфейс — исходный текст.
    const message: IMessageDto = {
      ...response.data,
      content: plain.text,
      entities: plain.entities,
    };

    return this.decryptReplyPreview(chatId, message, chatContext);
  }

  /**
   * Удаляет сообщения одного чата (#840): `forEveryone` — у всех (только
   * свои), иначе только у себя. До 100 за раз, всё или ничего.
   */
  async deleteMessages(chatId: string, messageIds: string[], forEveryone: boolean) {
    const response = await this.apiClient.post<IDeleteMessageResponse>(
      API_ENDPOINTS.CHAT_MESSAGES_DELETE(chatId),
      { messageIds, forEveryone }
    );
    return response.data;
  }

  /**
   * Отмечает сообщения прочитанными и возвращает подтверждённые идентификаторы.
   * Обновление состояния — забота вызывающей стороны: сервис не знает о сторе.
   *
   * Список строится из того, что приняли на сервере, а не из кеша чата:
   * при первом открытии чата кеш ещё пуст, и отметка не доходила до интерфейса.
   */
  async markAsRead(chatId: string, messageIds: string[]) {
    const response = await this.apiClient.post<{ readIds?: string[]; lastReadAt?: string }>(
      API_ENDPOINTS.MESSAGE_READ,
      { chatId, messageIds }
    );

    /* Прочитанными помечается то, что учёл сервер (#506): свои и удалённые
       он пропускает. Старый ответ без readIds — отправленные, как раньше. */
    return { ...response.data, readIds: response.data?.readIds ?? messageIds };
  }

  /**
   * Пересылка.
   *
   * Делается на клиенте: у каждого чата свой ключ, и серверная пересылка,
   * копирующая шифртекст как есть, дала бы в целевом чате сообщение,
   * которое не расшифруется никогда. Поэтому текст берётся уже
   * расшифрованным — из ленты, откуда его и выбрали, — и шифруется
   * заново ключом целевого чата.
   *
   * Пометку «переслано» ставит сервер по `forwardedFrom`: он проверяет,
   * что нам видно пересылаемое сообщение, и сам подставляет имя автора.
   * Передаётся всегда идентификатор того сообщения, что пересылаем, даже
   * если оно само переслано, — до оригинала сервер дойдёт сам (#358).
   *
   * Всё уходит одной пачкой (#808): комментарий первым, обычным
   * сообщением, за ним пересланные в том порядке, в каком переданы. Пачка
   * пишется целиком или не пишется вовсе.
   */
  async forwardMessages(
    targetChatId: string,
    originals: IMessageDto[],
    comment: string = '',
    commentEntities: IMessageEntity[] = []
  ): Promise<IMessageDto[]> {
    // До подготовки: у файлов она означает загрузку, и грузить то, что
    // всё равно не уйдёт, незачем.
    if (originals.length + (comment.trim() ? 1 : 0) > MAX_MESSAGES_PER_SEND) {
      throw new Error(`Не больше ${MAX_MESSAGES_PER_SEND} сообщений за одну отправку`);
    }
    // По той же причине до подготовки — то, что сервер не примет: иначе
    // файлы перед таким сообщением загрузились бы впустую (#1061).
    for (const original of originals) {
      const refusal = forwardRefusal(original);
      if (refusal) throw new Error(refusal);
    }

    const chatContext = await this.getChatContext(targetChatId, 'encryption');
    const prepared: IPreparedSend[] = [];

    if (comment.trim()) {
      prepared.push(
        await this.prepareText(
          targetChatId,
          comment,
          'text',
          null,
          null,
          chatContext,
          commentEntities
        )
      );
    }

    for (const original of originals) {
      prepared.push(await this.prepareForward(original, targetChatId, chatContext));
    }

    return this.sendPrepared(targetChatId, prepared);
  }

  private async prepareForward(
    message: IMessageDto,
    targetChatId: string,
    chatContext: IChatContext
  ): Promise<IPreparedSend> {
    const content = message.content ?? '';
    const { mediaUrl: media, mediaOriginalUrl } = message as IMessageDto & {
      mediaUrl?: string | null;
      mediaOriginalUrl?: string;
    };

    // Стикер и GIF — ссылкой на тот же элемент каталога, как при обычной
    // отправке: шифрованную копию сервер не примет (#1061).
    if (message.type === 'sticker' || message.type === 'gif') {
      const catalogUrl = mediaOriginalUrl ?? media;
      if (!catalogUrl || !isCatalogMediaUrl(catalogUrl)) {
        throw new Error(UNAVAILABLE_MEDIA_REFUSAL);
      }
      return this.prepareCatalogMedia(catalogUrl, message.type, null, message.id);
    }

    if (ENCRYPTED_MEDIA_TYPES.has(message.type) && media) {
      const blob = await this.forwardedMediaBlob(message, media);

      return this.prepareMedia(
        targetChatId,
        blob,
        message.type as TMediaMessageType,
        content,
        null,
        message.id,
        chatContext,
        message.entities ?? [],
        message.type === 'voice' ? message.voice : undefined
      );
    }

    // Форматирование едет вместе с текстом и шифруется ключом нового чата.
    return this.prepareText(
      targetChatId,
      content,
      message.type,
      null,
      message.id,
      chatContext,
      message.entities ?? []
    );
  }

  /**
   * Файл пересылаемого сообщения — расшифрованный, из реестра.
   *
   * Читать его по адресу blob: через fetch нельзя: такой запрос подчиняется
   * CSP `connect-src`, а edge схему blob: там не разрешает
   * (backend-v2/internal/platform/httpx/httpx.go). На прод-сборке пересылка
   * файлов из-за этого падала, а dev-сервер CSP не ставит (#1060).
   *
   * Пока пересылка ждёт над полем ввода, реестр мог отпустить файл ради
   * места. Тогда он скачивается и расшифровывается заново, ключом исходного
   * чата, — тем же путём, что при показе в ленте.
   */
  private async forwardedMediaBlob(message: IMessageDto, objectUrl: string): Promise<Blob> {
    const held = mediaBlobByUrl(objectUrl);
    if (held) return held;

    const restored = await this.resolveMediaForDisplay(message.chatId, message);
    const blob = restored.mediaUrl ? mediaBlobByUrl(restored.mediaUrl) : undefined;
    if (blob) return blob;

    throw new Error('Файл пересылаемого сообщения недоступен');
  }

  async listReactions(messageId: string) {
    return this.apiClient
      .get<IReactionsResponse>(API_ENDPOINTS.MESSAGE_REACTIONS(messageId))
      .then((response) => response.data?.reactions ?? []);
  }

  async listReactionAuthors(messageId: string, emoji: string, cursor?: string, limit?: number) {
    const params: Record<string, string | number> = { emoji };
    if (cursor) params.cursor = cursor;
    if (typeof limit === 'number') params.limit = limit;

    return this.apiClient
      .get<IReactionAuthorsPage>(API_ENDPOINTS.MESSAGE_REACTION_USERS(messageId), params)
      .then((response) => response.data);
  }

  async listPins(chatId: string, scope: 'chat' | 'personal' = 'chat') {
    const pins: IPinnedDto[] = [];
    let cursor: string | undefined;
    const seen = new Set<string>();
    do {
      const url =
        scope === 'chat'
          ? API_ENDPOINTS.CHAT_PINS(chatId)
          : `${API_ENDPOINTS.CHAT_PINS(chatId)}?${new URLSearchParams({ scope, limit: '100', ...(cursor ? { cursor } : {}) })}`;
      const response = await this.apiClient.get<IPinnedListResponse & { nextCursor?: string }>(url);
      pins.push(...(response.data?.pins ?? []));
      cursor = scope === 'personal' ? response.data?.nextCursor : undefined;
      if (cursor && seen.has(cursor)) throw new Error('Repeated personal pins cursor');
      if (cursor) seen.add(cursor);
    } while (cursor);

    const chatContext = await this.getChatContext(chatId, 'decryption');

    return sortMessagesChronologically<IPinnedDto>(
      await Promise.all(
        pins.map(async (item: IPinnedDto) => ({
          ...item,
          message: await this.processMessageForDisplay(chatId, item.message, chatContext),
        }))
      )
    );
  }

  async pinMessage(chatId: string, messageId: string, scope: 'chat' | 'personal' = 'chat') {
    const response = await this.apiClient.post<ISuccessResponse>(
      `${API_ENDPOINTS.CHAT_PIN_MESSAGE(chatId, messageId)}?scope=${scope}`
    );

    return response.data;
  }

  async unpinMessage(chatId: string, messageId: string, scope: 'chat' | 'personal' = 'chat') {
    const response = await this.apiClient.delete(
      `${API_ENDPOINTS.CHAT_PIN_MESSAGE(chatId, messageId)}?scope=${scope}`
    );

    return response.data;
  }

  async reactToMessage(messageId: string, emoji: string | null): Promise<IReactionsResponse> {
    return this.apiClient
      .put<IReactionsResponse>(API_ENDPOINTS.MESSAGE_REACT(messageId), { emoji })
      .then((response) => response.data);
  }
}
