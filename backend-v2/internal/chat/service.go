package chat

import (
	"context"
	"craneapp/backend-v2/internal/platform/mediarefs"
	"craneapp/backend-v2/internal/platform/privacy"
	"craneapp/backend-v2/internal/presence"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"
)

var (
	ErrNotFound        = errors.New("chat not found")
	ErrForbidden       = errors.New("access denied")
	ErrInvalidInput    = errors.New("invalid input")
	ErrUserNotFound    = errors.New("user not found")
	ErrBlockedByUser   = errors.New("blocked by user")
	ErrCallsForbidden  = errors.New("calls forbidden by privacy")
	ErrInvalidChatType = errors.New("invalid chat type")
	// ErrGroupCallsUnavailable — в MVP звонки только один на один (#715).
	ErrGroupCallsUnavailable     = errors.New("group calls are not available")
	ErrAlreadyMember             = errors.New("user already in group")
	ErrUserBanned                = errors.New("user is banned")
	ErrOwnershipTransferRequired = errors.New("ownership transfer required")
	ErrNotMember                 = errors.New("user is not a member")
	ErrOwnershipConflict         = errors.New("ownership changed concurrently")
	ErrMemberNotFound            = errors.New("member not found")
	ErrStateUnchanged            = errors.New("state unchanged")
	ErrMemberMuted               = errors.New("member is muted")
	ErrCannotModerateTarget      = errors.New("cannot moderate target")
	ErrStickerCannotBeEdited     = errors.New("sticker cannot be edited")
)

type Chat struct {
	CanCall       bool   `json:"canCall"`
	ID            string `json:"id"`
	Type          string `json:"type"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	AvatarURL     string `json:"avatarUrl"`
	PeerPublicKey string `json:"peerPublicKey,omitempty"`
	PeerID        string `json:"peerId,omitempty"`
	PeerIsOnline  bool   `json:"peerIsOnline,omitempty"`
	PeerLastSeen  string `json:"peerLastSeen,omitempty"`
	// PeerLastSeenApprox — приблизительное время вместо скрытого (#791):
	// recently, within_week, within_month, long_ago.
	PeerLastSeenApprox string `json:"peerLastSeenApprox,omitempty"`
	// IsBlockedByPeer — собеседник заблокировал вас: писать и звонить нельзя (#760).
	IsBlockedByPeer bool `json:"isBlockedByPeer,omitempty"`
	// IsPeerBlocked — вы заблокировали собеседника.
	IsPeerBlocked bool                `json:"isPeerBlocked,omitempty"`
	OwnerID       string              `json:"ownerId"`
	Role          string              `json:"role"`
	IsPinned      bool                `json:"isPinned"`
	IsArchived    bool                `json:"isArchived"`
	LastReadAt    string              `json:"lastReadAt,omitempty"`
	CreatedAt     string              `json:"createdAt"`
	UpdatedAt     string              `json:"updatedAt"`
	MemberCount   int                 `json:"memberCount"`
	LastMessageAt string              `json:"lastMessageAt,omitempty"`
	UnreadCount   int                 `json:"unreadCount"`
	LastMessage   *LastMessagePreview `json:"lastMessage,omitempty"`

	// Personal preference of the authenticated member (#560).
	KeepEmpty               bool `json:"keepEmpty"`
	HideNotificationPreview bool `json:"hideNotificationPreview"`
	// Personal message alerts, independent of moderator member mute (#559).
	IsMuted    bool   `json:"isMuted"`
	MutedUntil string `json:"mutedUntil,omitempty"`
}

type LastMessagePreview struct {
	UpdatedAt  string           `json:"updatedAt,omitempty"`
	IsEdited   *bool            `json:"isEdited,omitempty"`
	ID         string           `json:"id"`
	Content    string           `json:"content"`
	Entities   MessageEntities  `json:"entities"`
	Type       string           `json:"type"`
	SenderID   string           `json:"senderId,omitempty"`
	SenderName string           `json:"senderName"`
	Reactions  MessageReactions `json:"reactions"`
	// DeliveredAt, ReadAt — у своего последнего сообщения (#657).
	DeliveredAt string `json:"deliveredAt,omitempty"`
	ReadAt      string `json:"readAt,omitempty"`
}

type Member struct {
	ID          string         `json:"id"`
	Username    string         `json:"username"`
	FirstName   string         `json:"firstName"`
	LastName    string         `json:"lastName"`
	AvatarURL   string         `json:"avatarUrl"`
	Role        string         `json:"role"`
	Permissions map[string]any `json:"permissions"`
	MutedUntil  string         `json:"mutedUntil,omitempty"`
	MutedAt     string         `json:"mutedAt,omitempty"`
	JoinedAt    string         `json:"joinedAt"`
}

type Message struct {
	ID                  string              `json:"id"`
	ChatID              string              `json:"chatId"`
	SenderID            string              `json:"senderId"`
	SenderName          string              `json:"senderName,omitempty"`
	SenderFirstName     string              `json:"senderFirstName"`
	SenderAvatar        string              `json:"senderAvatar,omitempty"`
	Content             string              `json:"content"`
	Entities            MessageEntities     `json:"entities"`
	ReplyPreview        *LastMessagePreview `json:"replyPreview,omitempty"`
	Type                string              `json:"type"`
	ReplyTo             *string             `json:"replyTo,omitempty"`
	ReplyToMessageID    *string             `json:"replyToMessageId,omitempty"`
	ReplySenderName     string              `json:"replySenderName,omitempty"`
	ReplyToSenderName   string              `json:"replyToSenderName,omitempty"`
	Reactions           MessageReactions    `json:"reactions"`
	Metadata            map[string]any      `json:"metadata,omitempty"`
	IsForwarded         bool                `json:"isForwarded"`
	ForwardedSenderName string              `json:"forwardedSenderName,omitempty"`
	// ForwardedSenderID — автор оригинала, чтобы открыть его профиль. Только
	// когда его правило «Пересылка» разрешило ссылку (#785).
	ForwardedSenderID string  `json:"forwardedSenderId,omitempty"`
	IsPinned          bool    `json:"isPinned"` // Deprecated alias of IsChatPinned.
	IsChatPinned      bool    `json:"isChatPinned"`
	IsPersonalPinned  bool    `json:"isPersonalPinned"`
	IsEdited          bool    `json:"isEdited"`
	CreatedAt         string  `json:"createdAt"`
	UpdatedAt         string  `json:"updatedAt"`
	DeletedAt         *string `json:"deletedAt,omitempty"`
	// DeliveredAt, ReadAt — только у своих сообщений (#657): когда граница
	// другого участника впервые перешла сообщение. Пусто — ещё нет.
	DeliveredAt string `json:"deliveredAt,omitempty"`
	ReadAt      string `json:"readAt,omitempty"`
}

type Service struct {
	db *sql.DB
	ws realtimeServer
	// push — уведомления на устройства (#717); nil — выключены.
	push pushNotifier
	// presence — единый источник online-состояния (Redis Store); nil, если presence не используется.
	presence presence.Store
	// mls — лимиты MLS; nil только в тестах.
	mls *mlsLimits
}

type realtimeServer interface {
	CallRooms() *CallRoomManager
	IsUserConnected(userID string) bool
	BroadcastToChat(chatID string, message []byte, excludeUserID string)
	BroadcastToUsers(userIDs []string, message []byte)
}

const (
	maxMediaFilenameBytes = 255
	maxMediaSizeBytes     = 100 << 20
	savedMessagesTitle    = "Избранное"
)

func sanitizeMediaFilename(filename string) string {
	filename = path.Base(strings.ReplaceAll(strings.TrimSpace(filename), `\`, "/"))
	if filename == "." || filename == "/" {
		return ""
	}
	for len(filename) > maxMediaFilenameBytes {
		_, size := utf8.DecodeLastRuneInString(filename)
		filename = filename[:len(filename)-size]
	}
	return filename
}

// mediaURLPrefix — относительный путь вложения в сервисе медиа (#871, #973).
const mediaURLPrefix = "/api/v2/media/"

// MediaAttachment — вложение сообщения, каким его подтвердил сервер (#871).
type MediaAttachment struct {
	FileName  string
	SizeBytes int64
	// Encryption — конверт шифрования из записи загрузки: он проверен при
	// загрузке, клиентскому варианту не доверяем. nil — файл не зашифрован.
	Encryption map[string]any
}

// ValidateMediaMetadata сверяет вложение с записью загрузки перед тем, как
// положить его в сообщение (#871). Адрес — только загрузка самого
// отправителя в сервисе медиа: чужой адрес получатель скачал бы теми же
// средствами, что и запросы к API. Пересылка этого не ломает: клиент
// перезаливает файл под ключ нового чата.
func (s *Service) ValidateMediaMetadata(ctx context.Context, userID, mediaURL, fileName string, sizeBytes int64, encrypted bool) (MediaAttachment, error) {
	if sizeBytes < 0 || sizeBytes > maxMediaSizeBytes {
		return MediaAttachment{}, ErrInvalidInput
	}
	uploadID, ok := strings.CutPrefix(mediaURL, mediaURLPrefix)
	if !ok || validate.Var(uploadID, "required,uuid") != nil {
		return MediaAttachment{}, ErrInvalidInput
	}
	fileName = sanitizeMediaFilename(fileName)

	var storedName, uploaderID, storedEncryption string
	var storedSize int64
	var storedEncrypted bool
	err := s.db.QueryRowContext(ctx, `
		SELECT filename, size_bytes, is_encrypted, encryption_key_id, uploader_id::text
		FROM media.uploads WHERE id = $1
	`, uploadID).Scan(&storedName, &storedSize, &storedEncrypted, &storedEncryption, &uploaderID)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaAttachment{}, ErrInvalidInput
	}
	if err != nil {
		return MediaAttachment{}, err
	}
	// Чужая загрузка — как несуществующая: вызывающему незачем знать, что
	// такой файл есть.
	if uploaderID != userID || storedEncrypted != encrypted {
		return MediaAttachment{}, ErrInvalidInput
	}

	storedName = sanitizeMediaFilename(storedName)
	if storedName != "" {
		if fileName != "" && fileName != storedName {
			return MediaAttachment{}, ErrInvalidInput
		}
		fileName = storedName
	}
	attachment := MediaAttachment{FileName: fileName, SizeBytes: sizeBytes}
	if !storedEncrypted {
		// A zero value keeps older clients working; the canonical stored size is
		// still used. Any explicitly supplied non-zero value must match exactly.
		if sizeBytes != 0 && sizeBytes != storedSize {
			return MediaAttachment{}, ErrInvalidInput
		}
		attachment.SizeBytes = storedSize
		return attachment, nil
	}
	if storedEncryption != "" {
		if err := json.Unmarshal([]byte(storedEncryption), &attachment.Encryption); err != nil {
			return MediaAttachment{}, fmt.Errorf("stored media encryption: %w", err)
		}
	}
	return attachment, nil
}

// ValidateCatalogMedia разрешает только доступные объекты каталога по
// относительному пути API (#973). Владение загрузкой здесь не требуется.
func (s *Service) ValidateCatalogMedia(ctx context.Context, mediaType, mediaURL string, encrypted bool) error {
	id, ok := strings.CutPrefix(mediaURL, mediaURLPrefix)
	if !ok || validate.Var(id, "required,uuid") != nil || encrypted {
		return ErrInvalidInput
	}
	var query string
	switch mediaType {
	case "sticker":
		query = `SELECT EXISTS (
			SELECT 1 FROM media.stickers
			WHERE id = $1 AND bucket <> '' AND object_key <> ''
		)`
	case "gif":
		query = `SELECT EXISTS (
			SELECT 1 FROM media.gifs g
			JOIN media.uploads u ON split_part(g.url, '/', 5)::uuid = u.id
			WHERE u.id = $1 AND NOT u.is_encrypted
			  AND lower(btrim(split_part(u.content_type, ';', 1))) = 'image/gif'
		)`
	default:
		return ErrInvalidInput
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrInvalidInput
	}
	return nil
}

func NewService(db *sql.DB, ws realtimeServer, presence presence.Store) *Service {
	return &Service{db: db, ws: ws, presence: presence, mls: newMLSLimitsFromEnv()}
}

// hydrateMessageFields дополняет сообщение для зрителя viewerID: цитата
// ответа на скрытое им сообщение показывается как на удалённое (#840).
func (s *Service) hydrateMessageFields(ctx context.Context, viewerID string, msg *Message) error {
	normalizeMessageTimes(msg)
	msg.SenderFirstName = msg.SenderName
	if msg.ReplyTo != nil {
		msg.ReplyToMessageID = msg.ReplyTo
		var preview LastMessagePreview
		err := s.db.QueryRowContext(ctx, `
				SELECT COALESCE(up.first_name, au.first_name, au.username, ''), m.id::text, m.content, m.entities, m.type, COALESCE(m.sender_id::text, ''), GREATEST(m.updated_at,m.created_at)::text, m.updated_at > m.created_at
				FROM messages.messages m
				LEFT JOIN auth.users au ON au.id = m.sender_id
				LEFT JOIN users.profiles up ON up.user_id = m.sender_id
				WHERE m.id = $1 AND m.chat_id = $2 AND m.deleted_at IS NULL
				  AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $3)
				    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
				                WHERE hist.user_id = $3 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
			`, *msg.ReplyTo, msg.ChatID, viewerID).Scan(&preview.SenderName, &preview.ID, &preview.Content, &preview.Entities, &preview.Type, &preview.SenderID, &preview.UpdatedAt, &preview.IsEdited)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		msg.ReplySenderName = preview.SenderName
		msg.ReplyToSenderName = preview.SenderName
		if err == nil {
			preview.UpdatedAt = canonicalMessageTime(preview.UpdatedAt)
			preview.Reactions = []Reaction{}
			msg.ReplyPreview = &preview
		}
	}
	if msg.Metadata != nil {
		forwardedFrom, _ := msg.Metadata["forwardedFrom"].(string)
		hidden, _ := msg.Metadata["forwardedHidden"].(bool)
		if forwardedFrom != "" || hidden {
			msg.IsForwarded = true
			if name, ok := msg.Metadata["forwardedSenderName"].(string); ok {
				msg.ForwardedSenderName = name
			}
			if forwardedFrom != "" {
				msg.ForwardedSenderID, _ = msg.Metadata["forwardedSenderId"].(string)
			}
			// Пересылки до #785 не хранят автора: он находится по исходному
			// сообщению. Правила тогда не было — ссылка была у всех.
			if forwardedFrom != "" && (msg.ForwardedSenderName == "" || msg.ForwardedSenderID == "") {
				var name, senderID string
				_ = s.db.QueryRowContext(ctx, `
					SELECT COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(m.sender_id::text, '')
					FROM messages.messages m
					LEFT JOIN auth.users au ON au.id = m.sender_id
					LEFT JOIN users.profiles up ON up.user_id = m.sender_id
					WHERE m.id::text = $1
				`, forwardedFrom).Scan(&name, &senderID)
				if msg.ForwardedSenderName == "" {
					msg.ForwardedSenderName = name
				}
				if msg.ForwardedSenderID == "" {
					msg.ForwardedSenderID = senderID
				}
			}
		}
	}
	return nil
}

func (s *Service) hydrateMessagesFields(ctx context.Context, viewerID string, messages []Message) error {
	for i := range messages {
		if err := s.hydrateMessageFields(ctx, viewerID, &messages[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) loadReactionsByMessageIDs(ctx context.Context, userID string, messageIDs []string) (map[string][]Reaction, error) {
	reactionsByMessageID := make(map[string][]Reaction, len(messageIDs))

	if len(messageIDs) == 0 {
		return reactionsByMessageID, nil
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id::text,
		       emoji,
		       COUNT(*) AS cnt,
		       BOOL_OR(user_id = $2) AS my_reaction
		FROM messages.reactions
		WHERE message_id = ANY($1::uuid[])
		GROUP BY message_id, emoji
		ORDER BY message_id, cnt DESC, emoji
	`, pq.Array(messageIDs), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var messageID string
		var reaction Reaction

		if err := rows.Scan(
			&messageID,
			&reaction.Emoji,
			&reaction.Count,
			&reaction.MyReaction,
		); err != nil {
			return nil, err
		}

		reactionsByMessageID[messageID] = append(reactionsByMessageID[messageID], reaction)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return reactionsByMessageID, nil
}

func (s *Service) hydrateMessagesReactions(ctx context.Context, userID string, messages []Message) error {
	messageIDs := make([]string, 0, len(messages))

	for i := range messages {
		messages[i].Reactions = []Reaction{}
		messageIDs = append(messageIDs, messages[i].ID)
	}

	reactionsByMessageID, err := s.loadReactionsByMessageIDs(ctx, userID, messageIDs)
	if err != nil {
		return err
	}

	for i := range messages {
		reactions, ok := reactionsByMessageID[messages[i].ID]
		if ok {
			messages[i].Reactions = reactions
		}
	}

	return nil
}

func (s *Service) hydrateChatsLastMessageReactions(ctx context.Context, userID string, chats []Chat) error {
	messageIDs := make([]string, 0, len(chats))

	for i := range chats {
		lastMessage := chats[i].LastMessage
		if lastMessage != nil && lastMessage.ID != "" {
			lastMessage.Reactions = []Reaction{}
			messageIDs = append(messageIDs, lastMessage.ID)
		}
	}

	reactionsByMessageID, err := s.loadReactionsByMessageIDs(ctx, userID, messageIDs)
	if err != nil {
		return err
	}

	for i := range chats {
		lastMessage := chats[i].LastMessage
		if lastMessage != nil && lastMessage.ID != "" {
			reactions, ok := reactionsByMessageID[lastMessage.ID]
			if ok {
				lastMessage.Reactions = reactions
			}
		}
	}
	return nil
}

func (s *Service) CallRooms() *CallRoomManager {
	return s.ws.CallRooms()
}

func (s *Service) List(ctx context.Context, userID string, archived bool) ([]Chat, error) {
	// Человек загрузил список чатов — пришедшее ему доставлено (#657).
	s.markDeliveredOnLoad(ctx, userID, "")
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id::text, c.type,
		       CASE WHEN c.type = 'private' THEN
		         COALESCE(
		           NULLIF(TRIM(COALESCE(peer.first_name,'') ||
		             CASE WHEN COALESCE(peer.last_name,'') != '' THEN ' ' || peer.last_name ELSE '' END), ''),
		           peer.display_username
		         )
		       ELSE c.title END,
		       c.description,
		       CASE WHEN c.type = 'private' THEN COALESCE(peer.avatar_url, '') ELSE COALESCE(c.avatar_url, '') END,
		       c.owner_id::text, cm.role,
		       COALESCE(cs.is_pinned, FALSE), COALESCE(cs.is_archived, FALSE),
			       COALESCE(cs.last_read_at::text, ''), c.created_at::text, c.updated_at::text,
			       COUNT(DISTINCT cm_all.user_id)::int, COALESCE(MAX(m.created_at)::text, ''),
			       COALESCE(peer.peer_id, ''),
			       COALESCE(peer.is_online, FALSE), COALESCE(peer.last_seen, ''),
			       COUNT(DISTINCT m.id) FILTER (
			         WHERE (cs.last_read_at IS NULL OR m.created_at > cs.last_read_at)
			           AND (m.sender_id IS NULL OR m.sender_id <> $1)
		       )::int,
		       COALESCE(lm.id::text, ''), COALESCE(lm.sender_id::text, ''), lm.content, lm.entities, lm.type, COALESCE(lm_up.first_name, lm_au.first_name, lm_au.username, ''),
		       peer.privacy, COALESCE(peer.blocks_viewer, FALSE), peer.exceptions,
		       peer.viewer_privacy, COALESCE(peer.viewer_blocks, FALSE), peer.viewer_exceptions,
		       COALESCE(cs.keep_empty, FALSE), COALESCE(cs.hide_notification_preview, FALSE),
		       COALESCE(cs.notifications_muted_at IS NOT NULL AND
		         (cs.notifications_muted_until IS NULL OR cs.notifications_muted_until > NOW()), FALSE),
		       CASE WHEN cs.notifications_muted_at IS NOT NULL AND cs.notifications_muted_until > NOW()
		         THEN to_char(cs.notifications_muted_until AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')
		         ELSE '' END
		FROM chats.chats c
		JOIN chats.members cm ON cm.chat_id = c.id AND cm.user_id = $1
		LEFT JOIN chats.user_chat_settings cs ON cs.chat_id = c.id AND cs.user_id = $1
		LEFT JOIN chats.members cm_all ON cm_all.chat_id = c.id
		LEFT JOIN messages.messages m ON m.chat_id = c.id AND m.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $1)
		    AND (cs.cleared_through IS NULL OR m.created_at > cs.cleared_through)
		LEFT JOIN LATERAL (
		  SELECT au.id::text AS peer_id,
			         COALESCE(up.first_name, au.first_name, '') AS first_name,
			         COALESCE(up.last_name,  au.last_name,  '') AS last_name,
			         -- Сырые данные: что из них видно зрителю, решает
			         -- privacy.Decide в scanChats (#783, #784) — по настройкам собеседника,
			         -- блокировке и исключениям, как во всех остальных местах.
			         COALESCE(up.avatar_url, '') AS avatar_url,
			         au.username AS display_username,
			         -- «В сети» — живое WebSocket-подключение (#780): отметка свежее
			         -- presence.LeaseTTL (75 секунд).
			         COALESCE(pr.online AND pr.last_seen_at > NOW() - INTERVAL '75 seconds', FALSE) AS is_online,
			         COALESCE(to_char(pr.last_seen_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), '') AS last_seen,
			         ps.privacy_settings AS privacy,
			         EXISTS(SELECT 1 FROM users.blocked_users b WHERE b.user_id = pm.user_id AND b.blocked_user_id = $1) AS blocks_viewer,
			         (SELECT jsonb_object_agg(e.rule, e.allow) FROM users.privacy_exceptions e WHERE e.owner_id = pm.user_id AND e.user_id = $1) AS exceptions,
			         -- Взаимность (#791): то же о зрителе по отношению к собеседнику.
			         (SELECT vs.privacy_settings FROM users.settings vs WHERE vs.user_id = $1) AS viewer_privacy,
			         EXISTS(SELECT 1 FROM users.blocked_users b WHERE b.user_id = $1 AND b.blocked_user_id = pm.user_id) AS viewer_blocks,
			         (SELECT jsonb_object_agg(e.rule, e.allow) FROM users.privacy_exceptions e WHERE e.owner_id = $1 AND e.user_id = pm.user_id) AS viewer_exceptions
			  FROM chats.members pm
			  JOIN auth.users au ON au.id = pm.user_id
			  LEFT JOIN users.profiles up ON up.user_id = pm.user_id
			  LEFT JOIN users.settings ps ON ps.user_id = pm.user_id
			  LEFT JOIN users.presence pr ON pr.user_id = pm.user_id
		  WHERE pm.chat_id = c.id AND pm.user_id != $1
		  LIMIT 1
		) peer ON c.type = 'private'
		LEFT JOIN LATERAL (
		  SELECT lmm.id, lmm.sender_id, lmm.content, lmm.entities, lmm.type
		  FROM messages.messages lmm
		  WHERE lmm.chat_id = c.id AND lmm.deleted_at IS NULL
		    AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = lmm.id AND hm.user_id = $1)
		      AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                  WHERE hist.user_id = $1 AND hist.chat_id = lmm.chat_id AND hist.cleared_through >= lmm.created_at))
		  ORDER BY lmm.created_at DESC
		  LIMIT 1
		) lm ON TRUE
		LEFT JOIN auth.users lm_au ON lm_au.id = lm.sender_id
		LEFT JOIN users.profiles lm_up ON lm_up.user_id = lm.sender_id
			WHERE COALESCE(cs.is_archived, FALSE) = $2
			GROUP BY c.id, cm.role, cs.is_pinned, cs.is_archived, cs.last_read_at, cs.keep_empty, cs.hide_notification_preview, cs.notifications_muted_at, cs.notifications_muted_until,
			         peer.peer_id, peer.first_name, peer.last_name, peer.avatar_url, peer.display_username,
			         peer.is_online, peer.last_seen, peer.privacy, peer.blocks_viewer, peer.exceptions,
			         peer.viewer_privacy, peer.viewer_blocks, peer.viewer_exceptions,
			         lm.id, lm.sender_id, lm.content, lm.entities, lm.type, lm_up.first_name, lm_au.first_name, lm_au.username
		ORDER BY COALESCE(cs.is_pinned, FALSE) DESC, MAX(m.created_at) DESC NULLS LAST, c.updated_at DESC
	`, userID, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	chats, err := scanChats(rows)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateChatsLastMessageReactions(ctx, userID, chats); err != nil {
		return nil, err
	}
	if err := s.hydrateChatsLastMessageReceipts(ctx, userID, chats); err != nil {
		return nil, err
	}
	return chats, nil
}

func (s *Service) Get(ctx context.Context, userID, chatID string) (Chat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id::text, c.type,
		       CASE WHEN c.type = 'private' THEN
		         COALESCE(
		           NULLIF(TRIM(COALESCE(peer.first_name,'') ||
		             CASE WHEN COALESCE(peer.last_name,'') != '' THEN ' ' || peer.last_name ELSE '' END), ''),
		           peer.display_username
		         )
		       ELSE c.title END,
		       c.description,
		       CASE WHEN c.type = 'private' THEN COALESCE(peer.avatar_url, '') ELSE COALESCE(c.avatar_url, '') END,
		       c.owner_id::text, cm.role,
		       COALESCE(cs.is_pinned, FALSE), COALESCE(cs.is_archived, FALSE),
			       COALESCE(cs.last_read_at::text, ''), c.created_at::text, c.updated_at::text,
			       COUNT(DISTINCT cm_all.user_id)::int, COALESCE(MAX(m.created_at)::text, ''),
			       COALESCE(peer.peer_id, ''),
			       COALESCE(peer.is_online, FALSE), COALESCE(peer.last_seen, ''),
			       COUNT(DISTINCT m.id) FILTER (
			         WHERE (cs.last_read_at IS NULL OR m.created_at > cs.last_read_at)
			           AND (m.sender_id IS NULL OR m.sender_id <> $1)
		       )::int,
		       COALESCE(lm.id::text, ''), COALESCE(lm.sender_id::text, ''), lm.content, lm.entities, lm.type, COALESCE(lm_up.first_name, lm_au.first_name, lm_au.username, ''),
		       peer.privacy, COALESCE(peer.blocks_viewer, FALSE), peer.exceptions,
		       peer.viewer_privacy, COALESCE(peer.viewer_blocks, FALSE), peer.viewer_exceptions,
		       COALESCE(cs.keep_empty, FALSE), COALESCE(cs.hide_notification_preview, FALSE),
		       COALESCE(cs.notifications_muted_at IS NOT NULL AND
		         (cs.notifications_muted_until IS NULL OR cs.notifications_muted_until > NOW()), FALSE),
		       CASE WHEN cs.notifications_muted_at IS NOT NULL AND cs.notifications_muted_until > NOW()
		         THEN to_char(cs.notifications_muted_until AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')
		         ELSE '' END
		FROM chats.chats c
		JOIN chats.members cm ON cm.chat_id = c.id AND cm.user_id = $1
		LEFT JOIN chats.user_chat_settings cs ON cs.chat_id = c.id AND cs.user_id = $1
		LEFT JOIN chats.members cm_all ON cm_all.chat_id = c.id
		LEFT JOIN messages.messages m ON m.chat_id = c.id AND m.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $1)
		    AND (cs.cleared_through IS NULL OR m.created_at > cs.cleared_through)
		LEFT JOIN LATERAL (
		  SELECT au.id::text AS peer_id,
			         COALESCE(up.first_name, au.first_name, '') AS first_name,
			         COALESCE(up.last_name,  au.last_name,  '') AS last_name,
			         -- Сырые данные: что из них видно зрителю, решает
			         -- privacy.Decide в scanChats (#783, #784) — по настройкам собеседника,
			         -- блокировке и исключениям, как во всех остальных местах.
			         COALESCE(up.avatar_url, '') AS avatar_url,
			         au.username AS display_username,
			         -- «В сети» — живое WebSocket-подключение (#780): отметка свежее
			         -- presence.LeaseTTL (75 секунд).
			         COALESCE(pr.online AND pr.last_seen_at > NOW() - INTERVAL '75 seconds', FALSE) AS is_online,
			         COALESCE(to_char(pr.last_seen_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), '') AS last_seen,
			         ps.privacy_settings AS privacy,
			         EXISTS(SELECT 1 FROM users.blocked_users b WHERE b.user_id = pm.user_id AND b.blocked_user_id = $1) AS blocks_viewer,
			         (SELECT jsonb_object_agg(e.rule, e.allow) FROM users.privacy_exceptions e WHERE e.owner_id = pm.user_id AND e.user_id = $1) AS exceptions,
			         -- Взаимность (#791): то же о зрителе по отношению к собеседнику.
			         (SELECT vs.privacy_settings FROM users.settings vs WHERE vs.user_id = $1) AS viewer_privacy,
			         EXISTS(SELECT 1 FROM users.blocked_users b WHERE b.user_id = $1 AND b.blocked_user_id = pm.user_id) AS viewer_blocks,
			         (SELECT jsonb_object_agg(e.rule, e.allow) FROM users.privacy_exceptions e WHERE e.owner_id = $1 AND e.user_id = pm.user_id) AS viewer_exceptions
			  FROM chats.members pm
			  JOIN auth.users au ON au.id = pm.user_id
			  LEFT JOIN users.profiles up ON up.user_id = pm.user_id
			  LEFT JOIN users.settings ps ON ps.user_id = pm.user_id
			  LEFT JOIN users.presence pr ON pr.user_id = pm.user_id
		  WHERE pm.chat_id = c.id AND pm.user_id != $1
		  LIMIT 1
		) peer ON c.type = 'private'
		LEFT JOIN LATERAL (
		  SELECT lmm.id, lmm.sender_id, lmm.content, lmm.entities, lmm.type
		  FROM messages.messages lmm
		  WHERE lmm.chat_id = c.id AND lmm.deleted_at IS NULL
		    AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = lmm.id AND hm.user_id = $1)
		      AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                  WHERE hist.user_id = $1 AND hist.chat_id = lmm.chat_id AND hist.cleared_through >= lmm.created_at))
		  ORDER BY lmm.created_at DESC
		  LIMIT 1
		) lm ON TRUE
		LEFT JOIN auth.users lm_au ON lm_au.id = lm.sender_id
		LEFT JOIN users.profiles lm_up ON lm_up.user_id = lm.sender_id
			WHERE c.id = $2
			GROUP BY c.id, cm.role, cs.is_pinned, cs.is_archived, cs.last_read_at, cs.keep_empty, cs.hide_notification_preview, cs.notifications_muted_at, cs.notifications_muted_until,
			         peer.peer_id, peer.first_name, peer.last_name, peer.avatar_url, peer.display_username,
			         peer.is_online, peer.last_seen, peer.privacy, peer.blocks_viewer, peer.exceptions,
			         peer.viewer_privacy, peer.viewer_blocks, peer.viewer_exceptions,
			         lm.id, lm.sender_id, lm.content, lm.entities, lm.type, lm_up.first_name, lm_au.first_name, lm_au.username
	`, userID, chatID)
	if err != nil {
		return Chat{}, err
	}
	defer rows.Close()
	chats, err := scanChats(rows)
	if err != nil {
		return Chat{}, err
	}
	if len(chats) == 0 {
		return Chat{}, ErrNotFound
	}
	if err := s.hydrateChatsLastMessageReactions(ctx, userID, chats); err != nil {
		return Chat{}, err
	}
	if err := s.hydrateChatsLastMessageReceipts(ctx, userID, chats); err != nil {
		return Chat{}, err
	}
	chat := chats[0]
	if chat.Type == "private" {
		chat.PeerPublicKey, err = s.peerPublicKey(ctx, userID, chatID)
		if err != nil {
			return Chat{}, err
		}
	}
	return chat, nil
}

func (s *Service) getChatInfo(ctx context.Context, userID, chatID string) (string, string, error) {
	var chatType, role string
	err := s.db.QueryRowContext(ctx, `SELECT c.type, cm.role
	FROM chats.chats c JOIN chats.members cm ON cm.chat_id = c.id WHERE c.id = $2 AND cm.user_id = $1`, userID, chatID).Scan(&chatType, &role)

	return chatType, role, err
}

// markKeyRotationNeeded поднимает пометку «нужна смена ключа» (#806).
//
// Вызывается в той же транзакции, что и изменение состава: иначе между
// ними ключ мог бы успеть раздаться новичку или остаться у ушедшего.
// Снимает пометку первая успешная запись новой эпохи — любым участником.
func markKeyRotationNeeded(ctx context.Context, tx *sql.Tx, chatID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE chats.chats SET key_rotation_needed = TRUE WHERE id = $1`, chatID)
	return err
}

func (s *Service) CreatePrivate(ctx context.Context, userID, peerID string) (string, bool, error) {
	if peerID == "" {
		return "", false, ErrInvalidInput
	}
	if peerID == userID {
		return s.createSelfChat(ctx, userID)
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }()

	var peerExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM auth.users WHERE id = $1 AND disabled_at IS NULL)`, peerID).Scan(&peerExists); err != nil {
		return "", false, err
	}
	if !peerExists {
		return "", false, ErrUserNotFound
	}
	var blocked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users.blocked_users WHERE user_id = $1 AND blocked_user_id = $2)`, peerID, userID).Scan(&blocked); err != nil {
		return "", false, err
	}
	if blocked {
		return "", false, ErrBlockedByUser
	}

	var existingID string
	err = tx.QueryRowContext(ctx, `
		SELECT c.id::text FROM chats.chats c
		JOIN chats.members a ON a.chat_id = c.id AND a.user_id = $1
		JOIN chats.members b ON b.chat_id = c.id AND b.user_id = $2
		WHERE c.type = 'private'
		LIMIT 1
	`, userID, peerID).Scan(&existingID)
	if err == nil {
		return existingID, true, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}

	var chatID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO chats.chats (type, title, owner_id)
		VALUES ('private', 'Private chat', $1)
		RETURNING id::text
	`, userID).Scan(&chatID); err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO chats.members (chat_id, user_id, role)
		VALUES ($1, $2, 'owner'), ($1, $3, 'member')
	`, chatID, userID, peerID); err != nil {
		return "", false, err
	}
	return chatID, false, tx.Commit()
}

// createSelfChat lazily creates the user's canonical Saved Messages chat.
//
// The partial unique index from migration 0034 is the source of truth for
// uniqueness. INSERT ... ON CONFLICT makes concurrent requests from several
// devices converge on the same chat without serializable retries. Re-inserting
// the membership also repairs an incomplete row left by an interrupted manual
// migration.
func (s *Service) createSelfChat(ctx context.Context, userID string) (string, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }()

	var chatID string
	created := true
	err = tx.QueryRowContext(ctx, `
		INSERT INTO chats.chats (type, title, owner_id)
		VALUES ('self', $2, $1)
		ON CONFLICT (owner_id) WHERE type = 'self' DO NOTHING
		RETURNING id::text
	`, userID, savedMessagesTitle).Scan(&chatID)
	if errors.Is(err, sql.ErrNoRows) {
		created = false
		err = tx.QueryRowContext(ctx, `
			SELECT id::text
			FROM chats.chats
			WHERE owner_id = $1 AND type = 'self'
		`, userID).Scan(&chatID)
	}
	if err != nil {
		return "", false, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO chats.members (chat_id, user_id, role)
		VALUES ($1, $2, 'owner')
		ON CONFLICT (chat_id, user_id) DO NOTHING
	`, chatID, userID); err != nil {
		return "", false, err
	}

	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return chatID, !created, nil
}

// CreateGroup creates a new group chat owned by ownerID and adds the
// given members. The owner is inserted with role "owner"; other members
// with role "member".
//
// All text fields (title, description, avatarURL) are trimmed of
// surrounding whitespace before validation and storage. An
// all-whitespace title or a title longer than maxTitleLen runes results
// in ErrInvalidInput. members may be empty: the group then has only its
// owner.
//
// All inserts run in a single transaction. On success it returns the ID
// of the newly created chat.
func (s *Service) CreateGroup(ctx context.Context, ownerID, title, description, avatarURL string, members []string) (string, error) {
	const method = "CreateGroup"

	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	avatarURL = strings.TrimSpace(avatarURL)

	// Duplicated in the handler, but kept here because the service is a
	// public boundary: callers other than the HTTP handler must not be
	// able to create a group with an invalid title. An empty members list
	// is fine: the owner is always added below, so the group starts with
	// one member and others can be added later.
	if title == "" {
		return "", ErrInvalidInput
	}
	if utf8.RuneCountInString(title) > maxTitleLen {
		return "", ErrInvalidInput
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		slog.ErrorContext(ctx, "failed to begin transaction",
			"layer", "service",
			"method", method,
			"err", err,
			"owner_id", ownerID,
		)
		return "", err
	}
	// Rollback is a no-op after Commit, so an explicit error check is
	// not useful here.
	defer func() { _ = tx.Rollback() }()

	uploadID, err := groupAvatarUpload(ctx, tx, ownerID, avatarURL)
	if err != nil {
		return "", err
	}
	var chatID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO chats.chats (type, title, description, avatar_url, owner_id)
		VALUES ('group', $1, $2, $3, $4)
		RETURNING id::text
	`, title, description, avatarURL, ownerID).Scan(&chatID); err != nil {
		slog.ErrorContext(ctx, "failed to insert group chat",
			"layer", "service",
			"method", method,
			"err", err,
			"owner_id", ownerID,
		)
		return "", err
	}

	if uploadID != "" {
		if err := mediarefs.ReplaceOwner(ctx, tx, mediarefs.ChatAvatar, chatID, uploadID); err != nil {
			return "", err
		}
	}

	// The owner is always a member; tracking seen IDs here prevents
	// duplicates and lets the loop below skip ownerID if it appears in
	// the members slice.
	seen := map[string]bool{ownerID: true}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO chats.members (chat_id, user_id, role) VALUES ($1, $2, $3)`,
		chatID, ownerID, "owner",
	); err != nil {
		slog.ErrorContext(ctx, "failed to insert owner as member",
			"layer", "service",
			"method", method,
			"err", err,
			"chat_id", chatID,
			"owner_id", ownerID,
		)
		return "", err
	}

	// The SELECT filters out unknown and disabled users; ON CONFLICT
	// covers a race with a concurrent insert of the same membership.
	for _, memberID := range members {
		if memberID == "" || seen[memberID] {
			continue
		}
		seen[memberID] = true

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO chats.members (chat_id, user_id, role)
			SELECT $1, id, $3 FROM auth.users WHERE id = $2 AND disabled_at IS NULL
			ON CONFLICT DO NOTHING
		`, chatID, memberID, "member"); err != nil {
			slog.ErrorContext(ctx, "failed to insert member into group",
				"layer", "service",
				"method", method,
				"err", err,
				"chat_id", chatID,
				"member_id", memberID,
			)
			return "", err
		}
	}

	if err := tx.Commit(); err != nil {
		slog.ErrorContext(ctx, "failed to commit transaction",
			"layer", "service",
			"method", method,
			"err", err,
			"chat_id", chatID,
			"owner_id", ownerID,
		)
		return "", err
	}

	return chatID, nil
}

// UpdateGroup updates the title, description, and/or avatar URL of a group
// chat. Nil arguments mean "leave unchanged"; non-nil values overwrite the
// stored value.
//
// The caller must be the chat owner or an admin. Returns ErrNotFound if the
// chat does not exist or the actor is not a member, ErrInvalidChatType if
// the chat is not a group, ErrForbidden if the actor lacks permission, and
// ErrInvalidInput if a provided field fails validation.
//
// On success it broadcasts a "chat_updated" event to all chat members when
// the WebSocket hub is configured.
func (s *Service) UpdateGroup(ctx context.Context, actorID, chatID string, title, description, avatarURL *string) (Chat, error) {
	const method = "UpdateGroup"

	var chatType, role string

	// Fetch chat type and the actor's role in a single round trip: both
	// are needed before any mutation, and combining them avoids a second
	// query that could race against concurrent membership changes.
	err := s.db.QueryRowContext(ctx, `
		SELECT c.type, m.role
		FROM chats.chats c
		JOIN chats.members m ON m.chat_id = c.id
		WHERE c.id = $1
		AND m.user_id = $2
	`, chatID, actorID).Scan(&chatType, &role)

	if errors.Is(err, sql.ErrNoRows) {
		// The join yields no rows both when the chat is missing and when
		// the actor is not a member; both cases map to ErrNotFound so we
		// do not leak chat existence to non-members.
		return Chat{}, ErrNotFound
	}

	if err != nil {
		slog.ErrorContext(ctx, "failed to query chat and role",
			"layer", "service",
			"method", method,
			"err", err,
			"chat_id", chatID,
			"actor_id", actorID,
		)
		return Chat{}, err
	}

	if title == nil && description == nil && avatarURL == nil {
		return Chat{}, ErrInvalidInput
	}

	// Normalize before validating. The handler already does this for
	// its own length check, but the service is a public boundary:
	// workers and scripts may call it directly and must not bypass
	// the invariant "no stored value has surrounding whitespace".
	title = trimString(title)
	description = trimString(description)
	avatarURL = trimString(avatarURL)

	if title != nil && *title == "" {
		return Chat{}, ErrInvalidInput
	}
	if title != nil && utf8.RuneCountInString(*title) > maxTitleLen {
		return Chat{}, ErrInvalidInput
	}

	if chatType != "group" {
		return Chat{}, ErrInvalidChatType
	}
	if role != "owner" && role != "admin" {
		return Chat{}, ErrForbidden
	}

	var q mediarefs.Execer = s.db
	var tx *sql.Tx
	uploadID := ""
	if avatarURL != nil {
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return Chat{}, err
		}
		defer func() { _ = tx.Rollback() }()
		uploadID, err = groupAvatarUpload(ctx, tx, actorID, *avatarURL)
		if err != nil {
			return Chat{}, err
		}
		q = tx
	}

	// COALESCE keeps the update idempotent for absent fields without
	// building dynamic SQL: a nil pointer becomes SQL NULL, which makes
	// COALESCE fall back to the existing column value.
	_, err = q.ExecContext(ctx, `
		UPDATE chats.chats
		SET title = COALESCE($1::text, title),
			description = COALESCE($2::text, description),
			avatar_url = COALESCE($3::text, avatar_url),
			updated_at = NOW()
		WHERE id = $4
		AND type = 'group'
	`, title, description, avatarURL, chatID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to update group chat",
			"layer", "service",
			"method", method,
			"err", err,
			"chat_id", chatID,
			"actor_id", actorID,
		)
		return Chat{}, err
	}

	if tx != nil {
		if err := mediarefs.ReplaceOwner(ctx, tx, mediarefs.ChatAvatar, chatID, uploadID); err != nil {
			return Chat{}, err
		}
		if err := tx.Commit(); err != nil {
			return Chat{}, err
		}
	}

	updatedChat, err := s.Get(ctx, actorID, chatID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to reload chat after update",
			"layer", "service",
			"method", method,
			"err", err,
			"chat_id", chatID,
			"actor_id", actorID,
		)
		return Chat{}, err
	}

	if s.ws != nil {
		payload, err := json.Marshal(map[string]any{
			"type":   "chat_updated",
			"chatId": chatID,
			"chat":   updatedChat,
		})
		if err != nil {
			// Marshaling failure is non-fatal: the DB is already updated,
			// and rolling back here would only hide the real problem.
			// The event is dropped and the error is logged for visibility.
			slog.WarnContext(ctx, "failed to marshal chat_updated event",
				"layer", "service",
				"method", method,
				"err", err,
				"chat_id", chatID,
			)
		} else {
			s.ws.BroadcastToChat(chatID, payload, "")
		}
	}

	return updatedChat, nil
}

func (s *Service) DeleteChat(ctx context.Context, actorID, chatID string) error {
	role, err := s.memberRole(ctx, actorID, chatID)
	if err != nil {
		return err
	}
	if role != "owner" {
		return ErrForbidden
	}

	_, err = s.db.ExecContext(ctx, `DELETE FROM chats.chats WHERE id = $1`, chatID)
	if err == nil {
		s.invalidateMembers(chatID)
	}
	return err
}

// invalidateMembers — состав участников изменился: «печатает» (#866)
// опирается на кеш участников и не должен видеть старый список.
func (s *Service) invalidateMembers(chatID string) {
	if cache, ok := s.ws.(interface{ InvalidateChatMembers(string) }); ok {
		cache.InvalidateChatMembers(chatID)
	}
}

func (s *Service) Members(ctx context.Context, userID, chatID string) ([]Member, error) {
	if ok, err := s.isMember(ctx, userID, chatID); err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return nil, ErrForbidden
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT au.id::text, au.username, COALESCE(up.first_name, au.first_name), COALESCE(up.last_name, au.last_name),
		       COALESCE(up.avatar_url, ''), cm.role, cm.permissions, COALESCE(cm.muted_until::text, ''), COALESCE(cm.muted_at::text, ''), cm.joined_at::text
		FROM chats.members cm
		JOIN auth.users au ON au.id = cm.user_id
		LEFT JOIN users.profiles up ON up.user_id = au.id
		WHERE cm.chat_id = $1
		ORDER BY CASE cm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, au.username
	`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []Member
	for rows.Next() {
		var member Member
		var permissions jsonMap
		if err := rows.Scan(&member.ID, &member.Username, &member.FirstName, &member.LastName, &member.AvatarURL, &member.Role, &permissions, &member.MutedUntil, &member.MutedAt, &member.JoinedAt); err != nil {
			return nil, err
		}
		member.Permissions = map[string]any(permissions)
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return members, s.hideMemberPhotos(ctx, userID, members)
}

func (s *Service) SetMemberRole(ctx context.Context, actorID, chatID, memberID, role string) error {
	if role != "admin" && role != "member" {
		return ErrInvalidInput
	}
	if actorID == memberID {
		return ErrForbidden
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if chatType != "group" {
		return ErrInvalidChatType
	}
	if actorRole != "owner" {
		return ErrForbidden
	}

	var memberRole string
	err = s.db.QueryRowContext(ctx, `
		SELECT role FROM chats.members
		WHERE chat_id = $1 AND user_id = $2
	`, chatID, memberID).Scan(&memberRole)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMemberNotFound
	}
	if err != nil {
		return err
	}
	if memberRole == "owner" {
		return ErrForbidden
	}
	if memberRole == role {
		return nil
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE chats.members SET role = $1
		WHERE chat_id = $2 AND user_id = $3 AND role = $4
	`, role, chatID, memberID, memberRole)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrStateUnchanged
	}

	if s.ws != nil {
		payload, err := json.Marshal(MemberRoleUpdatedEvent{
			Type:   "chat_member_role_updated",
			ChatID: chatID,
			UserID: memberID,
			Role:   role,
		})
		if err != nil {
			slog.Error("failed to marshal member role event", "err", err, "chatID", chatID, "userID", memberID)
		} else {
			s.ws.BroadcastToChat(chatID, payload, "")
		}
	}
	return nil
}

func (s *Service) RemoveMember(ctx context.Context, actorID, chatID, memberID string) error {
	if actorID == memberID {
		return ErrForbidden
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if chatType != "group" {
		return ErrInvalidChatType
	}
	if actorRole != "owner" && actorRole != "admin" {
		return ErrForbidden
	}

	var memberRole string
	err = s.db.QueryRowContext(ctx, `
		SELECT role FROM chats.members
		WHERE chat_id = $1 AND user_id = $2
	`, chatID, memberID).Scan(&memberRole)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMemberNotFound
	}
	if err != nil {
		return err
	}
	if memberRole == "owner" {
		return ErrForbidden
	}
	if actorRole == "admin" && memberRole != "member" {
		return ErrForbidden
	}

	// Участника и личные настройки удаляем атомарно с пометкой смены ключа (#462): исключённый
	// не должен читать то, что напишут после него (#806).
	result, err := s.db.ExecContext(ctx, `
		WITH removed AS (
			DELETE FROM chats.members
			WHERE chat_id = $1 AND user_id = $2 AND role = $3
			RETURNING chat_id, user_id
		), cleaned AS (
			DELETE FROM chats.user_chat_settings cs
			USING removed r
			WHERE cs.chat_id = r.chat_id AND cs.user_id = r.user_id
		)
		UPDATE chats.chats SET key_rotation_needed = TRUE
		WHERE id IN (SELECT chat_id FROM removed)
	`, chatID, memberID, memberRole)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrStateUnchanged
	}
	s.invalidateMembers(chatID)

	if s.ws != nil {
		payload, err := json.Marshal(MemberRemovedEvent{
			Type:   "chat_member_removed",
			ChatID: chatID,
			UserID: memberID,
		})
		if err != nil {
			slog.Error("failed to marshal member removed event", "err", err, "chatID", chatID, "userID", memberID)
		} else {
			s.ws.BroadcastToChat(chatID, payload, "")
		}
	}
	return nil
}

func (s *Service) SetFlag(ctx context.Context, userID, chatID, flag string, value bool) error {
	if ok, err := s.isMember(ctx, userID, chatID); err != nil || !ok {
		if err != nil {
			return err
		}
		return ErrForbidden
	}
	column := "is_pinned"
	timestampColumn := "pinned_at"
	if flag == "archive" {
		column = "is_archived"
		timestampColumn = "archived_at"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chats.user_chat_settings (user_id, chat_id, `+column+`, `+timestampColumn+`)
		VALUES ($1, $2, $3, CASE WHEN $3 THEN NOW() ELSE NULL END)
		ON CONFLICT (user_id, chat_id) DO UPDATE SET
			`+column+` = EXCLUDED.`+column+`,
			`+timestampColumn+` = EXCLUDED.`+timestampColumn+`
	`, userID, chatID, value)
	return err
}

func (s *Service) MarkRead(ctx context.Context, userID, chatID string) error {
	if ok, err := s.isMember(ctx, userID, chatID); err != nil || !ok {
		if err != nil {
			return err
		}
		return ErrForbidden
	}
	// Весь чат до текущего момента (#599); граница и время — в журнал (#657).
	return s.advanceRead(ctx, `SELECT $1::uuid, $2::uuid, NOW()`, userID, chatID)
}

// ErrInvalidMessageIDs — среди отмечаемых прочитанными есть ID, которые не
// сообщения этого чата (#506).
var ErrInvalidMessageIDs = errors.New("message ids do not belong to the chat")

// MaxMarkReadIDs — столько сообщений отмечается прочитанными за раз.
const MaxMarkReadIDs = 500

// ReadMark — итог отметки прочтения: какие сообщения учтены и где теперь
// граница прочитанного чата.
type ReadMark struct {
	ReadIDs    []string `json:"readIds"`
	LastReadAt string   `json:"lastReadAt"`
}

// MarkMessagesRead отмечает прочитанными переданные сообщения (#506). Модель —
// отметка чата last_read_at, по ней считаются непрочитанные; граница —
// самое новое из учтённых сообщений, а не «сейчас»: иначе одно увиденное
// сообщение закрывало весь чат вместе с пришедшими позже. Граница не
// сдвигается назад — запоздалая отметка старого сообщения ничего не меняет.
//
// Все ID обязаны быть сообщениями этого чата — иначе ErrInvalidMessageIDs,
// и отметка не трогается. Свои и удалённые пропускаются: не ошибка, но и
// не граница. Время прочтения каждого сообщения — журнал сдвигов (#657,
// receipts.go).
func (s *Service) MarkMessagesRead(ctx context.Context, userID, chatID string, messageIDs []string) (ReadMark, error) {
	if ok, err := s.isMember(ctx, userID, chatID); err != nil || !ok {
		if err != nil {
			return ReadMark{}, err
		}
		return ReadMark{}, ErrForbidden
	}
	ids := uniqueStrings(messageIDs)
	if len(ids) == 0 || len(ids) > MaxMarkReadIDs {
		return ReadMark{}, ErrInvalidInput
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id::text, COALESCE(m.sender_id::text, ''), m.deleted_at IS NOT NULL,
		       (EXISTS (
		           SELECT 1 FROM messages.hidden_messages hm
		           WHERE hm.message_id = m.id AND hm.user_id = $3
		       ) OR EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                     WHERE hist.user_id = $3 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at)),
		       m.created_at
		FROM messages.messages m
		WHERE m.chat_id = $1 AND m.id = ANY($2::uuid[])
	`, chatID, pq.Array(ids), userID)
	if err != nil {
		return ReadMark{}, err
	}
	defer rows.Close()
	found := 0
	readIDs := []string{}
	var newest time.Time
	for rows.Next() {
		var id, senderID string
		var deleted, hidden bool
		var createdAt time.Time
		if err := rows.Scan(&id, &senderID, &deleted, &hidden, &createdAt); err != nil {
			return ReadMark{}, err
		}
		found++
		if deleted || hidden || senderID == userID {
			continue
		}
		readIDs = append(readIDs, id)
		if createdAt.After(newest) {
			newest = createdAt
		}
	}
	if err := rows.Err(); err != nil {
		return ReadMark{}, err
	}
	if found != len(ids) {
		return ReadMark{}, ErrInvalidMessageIDs
	}

	// Учесть нечего — граница прежняя. Иначе сдвиг вперёд и запись в журнал
	// (#657): время прочтения — момент первого сдвига через сообщение.
	if len(readIDs) > 0 {
		if err := s.advanceRead(ctx, `SELECT $1::uuid, $2::uuid, $3::timestamptz`, userID, chatID, newest); err != nil {
			return ReadMark{}, err
		}
	}
	var lastReadAt sql.NullString
	err = s.db.QueryRowContext(ctx, `
		SELECT last_read_at::text FROM chats.user_chat_settings WHERE user_id = $1 AND chat_id = $2
	`, userID, chatID).Scan(&lastReadAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return ReadMark{}, err
	}
	return ReadMark{ReadIDs: readIDs, LastReadAt: lastReadAt.String}, nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

type Ban struct {
	UserID      string  `json:"userId"`
	Username    string  `json:"username"`
	FirstName   string  `json:"firstName"`
	Reason      string  `json:"reason"`
	BannedUntil *string `json:"bannedUntil,omitempty"`
	CreatedAt   string  `json:"createdAt"`
}

type MemberAddedEvent struct {
	Type   string  `json:"type"`
	ChatID string  `json:"chatId"`
	Member *Member `json:"member"`
}

type MemberRoleUpdatedEvent struct {
	Type   string `json:"type"`
	ChatID string `json:"chatId"`
	UserID string `json:"userId"`
	Role   string `json:"role"`
}

type addMemberInput struct {
	ChatID string `validate:"required,uuid"`
	UserID string `validate:"required,uuid"`
}

type muteMemberInput struct {
	ActorID string `validate:"required,uuid"`
	ChatID  string `validate:"required,uuid"`
	UserID  string `validate:"required,uuid"`
}

type MemberMuteEvent struct {
	Type       string     `json:"type"`
	ChatID     string     `json:"chatId"`
	UserID     string     `json:"userId"`
	ByUserID   string     `json:"byUserId"`
	MutedUntil *time.Time `json:"mutedUntil"`
}

// MemberBanEvent — событие ban/unban участника; Type различает
// (chat_member_banned / chat_member_unbanned). При unban поля Reason и
// BannedUntil пустые ("" и null) — клиенты должны их игнорировать.
type MemberBanEvent struct {
	Type        string     `json:"type"`
	ChatID      string     `json:"chatId"`
	UserID      string     `json:"userId"`
	ByUserID    string     `json:"byUserId"`
	Reason      string     `json:"reason"`
	BannedUntil *time.Time `json:"bannedUntil"`
}

func (s *Service) AddMember(ctx context.Context, actorID, chatID, userID string) (*Member, error) {
	// 1. Валидация входных данных
	input := addMemberInput{ChatID: chatID, UserID: userID}
	if err := validate.Struct(input); err != nil {
		return nil, ErrInvalidInput
	}

	// 2. Проверка прав актора
	actorRole, err := s.memberRole(ctx, actorID, chatID)
	if err != nil {
		return nil, err
	}
	if actorRole != "owner" && actorRole != "admin" {
		return nil, ErrForbidden
	}

	// 3. Проверка типа чата
	var chatType string
	err = s.db.QueryRowContext(ctx, `SELECT type FROM chats.chats WHERE id = $1`, chatID).Scan(&chatType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if chatType != "group" {
		return nil, ErrInvalidChatType
	}

	// 4. Проверка существования и активности пользователя
	var exists bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM auth.users WHERE id = $1 AND disabled_at IS NULL)`, userID).Scan(&exists)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrUserNotFound
	}

	// 5. Транзакция: согласованная блокировка пары (chat, user) — та же
	// формула, что в BanMember, чтобы исключить гонку add/ban.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var lockDummy any
	if err := tx.QueryRowContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || ':' || $2))`, chatID, userID).Scan(&lockDummy); err != nil {
		return nil, err
	}

	// 6. Условная вставка: не выполняется при активном бане или существующем
	// membership. Пред-проверки не нужны — финальная истина в RowsAffected.
	res, err := tx.ExecContext(ctx, `
		INSERT INTO chats.members (chat_id, user_id, role)
		SELECT $1, $2, 'member'
		WHERE NOT EXISTS(
			SELECT 1 FROM chats.bans
			WHERE chat_id = $1 AND user_id = $2 AND (banned_until IS NULL OR banned_until > NOW())
		)
		ON CONFLICT DO NOTHING
	`, chatID, userID)
	if err != nil {
		return nil, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		// Различаем причину отказа: активный бан, затем membership.
		var banned bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM chats.bans WHERE chat_id = $1 AND user_id = $2 AND (banned_until IS NULL OR banned_until > NOW()))`,
			chatID, userID).Scan(&banned); err != nil {
			return nil, err
		}
		if banned {
			return nil, ErrUserBanned
		}
		var isMember bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM chats.members WHERE chat_id = $1 AND user_id = $2)`,
			chatID, userID).Scan(&isMember); err != nil {
			return nil, err
		}
		if isMember {
			return nil, ErrAlreadyMember
		}
		return nil, errors.New("member insert conflict without known reason")
	}

	// Новичок не должен читать написанное до него: текущий ключ ему не
	// раздаётся, сначала — новая эпоха (#806).
	if err := markKeyRotationNeeded(ctx, tx, chatID); err != nil {
		return nil, err
	}

	// 8. Получение и возврат объекта Member
	var permissions jsonMap
	var m Member
	err = tx.QueryRowContext(ctx, `
		SELECT au.id::text, au.username, COALESCE(up.first_name, au.first_name), COALESCE(up.last_name, au.last_name),
		COALESCE(up.avatar_url, ''), cm.role, cm.permissions, COALESCE(cm.muted_until::text, ''), COALESCE(cm.muted_at::text, ''), cm.joined_at::text
		FROM auth.users au
		JOIN chats.members cm ON cm.user_id = au.id
		LEFT JOIN users.profiles up ON up.user_id = au.id
		WHERE cm.chat_id = $1 AND au.id = $2
		`, chatID, userID).Scan(
		&m.ID,
		&m.Username,
		&m.FirstName,
		&m.LastName,
		&m.AvatarURL,
		&m.Role,
		&permissions,
		&m.MutedUntil,
		&m.MutedAt,
		&m.JoinedAt,
	)
	m.Permissions = map[string]any(permissions)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("added member not found after insertion")
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.invalidateMembers(chatID)

	// 9. Рассылка WebSocket-события
	if s.ws != nil {
		event := MemberAddedEvent{
			Type:   "chat_member_added",
			ChatID: chatID,
			Member: memberForBroadcast(m),
		}
		payload, err := json.Marshal(event)
		if err != nil {
			slog.Error("failed to marshal member_added event", "err", err, "chatID", chatID, "userID", userID)
		} else {
			s.ws.BroadcastToChat(chatID, payload, "")
		}
	}

	// Ответ — глазами добавившего.
	members := []Member{m}
	if err := s.hideMemberPhotos(ctx, actorID, members); err != nil {
		return nil, err
	}
	return &members[0], nil
}

// BanMember банит пользователя в групповом чате. Если цель — текущий
// участник, он удаляется из чата в той же транзакции. Не-участника можно
// забанить превентивно (он обязан существовать в auth.users).
//
// Гонки: первым запросом внутри транзакции берётся pg_advisory_xact_lock
// по паре (chat_id, user_id) — тот же lock берёт AddMember, поэтому
// параллельные add/ban одной пары сериализуются. Membership и существующий
// ban перечитываются уже после lock, внутри транзакции.
//
// Иерархия: owner банит admin/member, admin — только member (AssertCanModerate).
// Валидация (UUID, bannedUntil в прошлом, reason длиннее 500 рун) — до любого SQL.
// Повторный активный ban с теми же bannedUntil и reason — no-op без записей
// и событий; другие параметры или истёкший ban — upsert chats.bans и событие.
//
// WS-события при успехе: chat_member_banned в чат — всегда;
// chat_member_removed (reason "banned") в чат и адресное chat_member_banned
// забаненному — только если DELETE membership фактически удалил строку
// (RowsAffected == 1): при гонке с RemoveMember/LeaveChat ложных событий нет.
func (s *Service) BanMember(ctx context.Context, actorID, chatID, userID string, bannedUntil *time.Time, reason string) error {
	input := muteMemberInput{ActorID: actorID, ChatID: chatID, UserID: userID}
	if err := validate.Struct(input); err != nil {
		return ErrInvalidInput
	}
	if bannedUntil != nil && !bannedUntil.After(time.Now()) {
		return ErrInvalidInput
	}
	if utf8.RuneCountInString(reason) > 500 {
		return ErrInvalidInput
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if chatType != "group" {
		return ErrInvalidChatType
	}
	if actorRole != "owner" && actorRole != "admin" {
		return ErrForbidden
	}

	// Пользователь обязан существовать — и для ban участника, и для
	// превентивного ban не-участника.
	var userExists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM auth.users WHERE id = $1)`, userID).Scan(&userExists); err != nil {
		return err
	}
	if !userExists {
		return ErrUserNotFound
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Согласованная блокировка пары (chat, user): AddMember берёт тот же
	// lock до проверок membership/ban — гонка add/ban исключена.
	var lockDummy any
	if err := tx.QueryRowContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || ':' || $2))`, chatID, userID).Scan(&lockDummy); err != nil {
		return err
	}

	// Membership перечитываем внутри транзакции, после lock.
	memberToRemove := false
	var targetRole string
	err = tx.QueryRowContext(ctx, `
		SELECT role FROM chats.members WHERE user_id = $1 AND chat_id = $2
		`, userID, chatID).Scan(&targetRole)
	switch {
	case err == nil:
		if err := AssertCanModerate(actorRole, targetRole); err != nil {
			return err
		}
		memberToRemove = true
	case errors.Is(err, sql.ErrNoRows):
		// Цель не участник — превентивный ban.
	default:
		return err
	}

	// Существующий ban тоже перечитываем внутри транзакции (идемпотентность).
	var existingBannedUntil sql.NullTime
	var existingReason string
	err = tx.QueryRowContext(ctx, `
		SELECT banned_until, reason FROM chats.bans WHERE chat_id = $1 AND user_id = $2
		`, chatID, userID).Scan(&existingBannedUntil, &existingReason)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		active := !existingBannedUntil.Valid || existingBannedUntil.Time.After(time.Now())
		same := existingReason == reason && ((!existingBannedUntil.Valid && bannedUntil == nil) || (existingBannedUntil.Valid && bannedUntil != nil && existingBannedUntil.Time.Equal(*bannedUntil)))
		if active && same {
			return nil // повтор с тем же состоянием: ни записи, ни событий
		}
	}

	// Участника удаляем из чата; факт удаления определяет состав событий.
	memberRemoved := false
	if memberToRemove {
		res, err := tx.ExecContext(ctx, `DELETE FROM chats.members WHERE chat_id = $1 AND user_id = $2`, chatID, userID)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		memberRemoved = affected == 1
	}
	if memberRemoved {
		if _, err := tx.ExecContext(ctx, `DELETE FROM chats.user_chat_settings WHERE user_id = $1 AND chat_id = $2`, userID, chatID); err != nil {
			return err
		}
		if err := markKeyRotationNeeded(ctx, tx, chatID); err != nil {
			return err
		}
	}

	// Единый upsert: атомарен при гонке ban/unban, всегда затрагивает строку.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO chats.bans (chat_id, user_id, banned_by, reason, banned_until) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (chat_id, user_id) DO UPDATE SET banned_by = $3, reason = $4, banned_until = $5, created_at = NOW()
		`, chatID, userID, actorID, reason, bannedUntil); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	if memberRemoved {
		s.invalidateMembers(chatID)
	}

	if s.ws != nil {
		payload, _ := json.Marshal(MemberBanEvent{
			Type: "chat_member_banned", ChatID: chatID, UserID: userID,
			ByUserID: actorID, Reason: reason, BannedUntil: bannedUntil,
		})
		s.ws.BroadcastToChat(chatID, payload, "")
		if memberRemoved {
			removedPayload, _ := json.Marshal(MemberRemovedEvent{
				Type:   "chat_member_removed",
				ChatID: chatID,
				UserID: userID,
				Reason: "banned",
			})
			s.ws.BroadcastToChat(chatID, removedPayload, "")
			s.ws.BroadcastToUsers([]string{userID}, payload)
		}
	}
	return nil
}

func (s *Service) UnbanMember(ctx context.Context, actorID, chatID, userID string) error {
	input := muteMemberInput{ActorID: actorID, ChatID: chatID, UserID: userID}
	if err := validate.Struct(input); err != nil {
		return ErrInvalidInput
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if chatType != "group" {
		return ErrInvalidChatType
	}
	if actorRole != "owner" && actorRole != "admin" {
		return ErrForbidden
	}

	var exists bool
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM auth.users WHERE id = $1)
		`, userID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrUserNotFound
	}

	// Идемпотентность: событие шлём только если бан реально существовал и удалён
	res, err := s.db.ExecContext(ctx, `DELETE FROM chats.bans WHERE chat_id = $1 AND user_id = $2`, chatID, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return nil
	}
	if s.ws != nil {
		payload, _ := json.Marshal(MemberBanEvent{
			Type: "chat_member_unbanned", ChatID: chatID, UserID: userID, ByUserID: actorID,
		})
		s.ws.BroadcastToChat(chatID, payload, "")
	}
	return nil
}

type listBansInput struct {
	ChatID string `validate:"required,uuid"`
}

func (s *Service) ListBans(ctx context.Context, actorID, chatID string) ([]Ban, error) {
	input := listBansInput{ChatID: chatID}
	if err := validate.Struct(input); err != nil {
		return nil, ErrInvalidInput
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	if chatType != "group" {
		return nil, ErrInvalidChatType
	}
	if actorRole != "owner" && actorRole != "admin" {
		return nil, ErrForbidden
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.user_id::text, u.username, u.first_name, b.reason,
		       CASE WHEN b.banned_until IS NOT NULL THEN b.banned_until::text END, b.created_at::text
		FROM chats.bans b
		JOIN auth.users u ON u.id = b.user_id
		WHERE b.chat_id = $1 AND (b.banned_until IS NULL OR b.banned_until > NOW())
	`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bans []Ban
	for rows.Next() {
		var b Ban
		if err := rows.Scan(&b.UserID, &b.Username, &b.FirstName, &b.Reason, &b.BannedUntil, &b.CreatedAt); err != nil {
			return nil, err
		}
		bans = append(bans, b)
	}
	return bans, rows.Err()
}

func (s *Service) MuteMember(ctx context.Context, actorID, chatID, userID string, mutedUntil *time.Time) error {
	input := muteMemberInput{ActorID: actorID, ChatID: chatID, UserID: userID}
	if err := validate.Struct(input); err != nil {
		return ErrInvalidInput
	}
	if mutedUntil != nil && !mutedUntil.After(time.Now()) {
		return ErrInvalidInput
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if chatType != "group" {
		return ErrInvalidChatType
	}
	if actorRole != "owner" && actorRole != "admin" {
		return ErrForbidden
	}
	var targetRole string
	var mutedAt sql.NullTime
	var currentMutedUntil sql.NullTime
	err = s.db.QueryRowContext(ctx, `
		SELECT role, muted_at, muted_until FROM chats.members WHERE user_id = $1 AND chat_id = $2
		`, userID, chatID).Scan(&targetRole, &mutedAt, &currentMutedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMemberNotFound
	}
	if err != nil {
		return err
	}
	if err := AssertCanModerate(actorRole, targetRole); err != nil {
		return err
	}
	sameUntil := (!currentMutedUntil.Valid && mutedUntil == nil) || (currentMutedUntil.Valid && mutedUntil != nil && currentMutedUntil.Time.Equal(*mutedUntil))
	if mutedAt.Valid && sameUntil {
		return nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE chats.members SET muted_at = NOW(), muted_until = $3 WHERE chat_id = $1 AND user_id = $2 AND (muted_at IS NULL OR muted_until IS DISTINCT FROM $3)`, chatID, userID, mutedUntil)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		// Гонка: состояние изменилось между SELECT и UPDATE. Различаем
		// «участника удалили» и «нужное состояние уже достигнуто» —
		// событие публикуем только при фактическом изменении.
		var exists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chats.members WHERE chat_id = $1 AND user_id = $2)`, chatID, userID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrMemberNotFound
		}
		return nil
	}
	if s.ws != nil {
		payload, _ := json.Marshal(MemberMuteEvent{
			Type:       "chat_member_muted",
			ChatID:     chatID,
			UserID:     userID,
			ByUserID:   actorID,
			MutedUntil: mutedUntil,
		})
		s.ws.BroadcastToChat(chatID, payload, "")
	}
	return nil
}

func (s *Service) UnmuteMember(ctx context.Context, actorID, chatID, userID string) error {
	input := muteMemberInput{ActorID: actorID, ChatID: chatID, UserID: userID}
	if err := validate.Struct(input); err != nil {
		return ErrInvalidInput
	}
	chatType, actorRole, err := s.getChatInfo(ctx, actorID, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if chatType != "group" {
		return ErrInvalidChatType
	}
	if actorRole != "owner" && actorRole != "admin" {
		return ErrForbidden
	}

	var targetRole string
	var mutedAt sql.NullTime
	var currentMutedUntil sql.NullTime
	err = s.db.QueryRowContext(ctx, `
		SELECT role, muted_at, muted_until FROM chats.members WHERE user_id = $1 AND chat_id = $2
		`, userID, chatID).Scan(&targetRole, &mutedAt, &currentMutedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMemberNotFound
	}
	if err != nil {
		return err
	}

	if err := AssertCanModerate(actorRole, targetRole); err != nil {
		return err
	}
	if !mutedAt.Valid {
		return nil
	}

	res, err := s.db.ExecContext(ctx, `UPDATE chats.members SET muted_at = NULL, muted_until = NULL	WHERE chat_id = $1 AND user_id = $2 AND muted_at IS NOT NULL`, chatID, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		// Гонка: состояние изменилось между SELECT и UPDATE. Различаем
		// «участника удалили» и «нужное состояние уже достигнуто» —
		// событие публикуем только при фактическом изменении.
		var exists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chats.members WHERE chat_id = $1 AND user_id = $2)`, chatID, userID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrMemberNotFound
		}
		return nil
	}

	if s.ws != nil {
		payload, _ := json.Marshal(MemberMuteEvent{
			Type:     "chat_member_unmuted",
			ChatID:   chatID,
			UserID:   userID,
			ByUserID: actorID,
		})
		s.ws.BroadcastToChat(chatID, payload, "")
	}
	return nil
}

func (s *Service) MembersOnline(ctx context.Context, userID, chatID string) ([]string, error) {
	if ok, err := s.isMember(ctx, userID, chatID); err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return nil, ErrForbidden
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT cm.user_id::text
		FROM chats.members cm
		JOIN users.profiles p ON p.user_id = cm.user_id
		WHERE cm.chat_id = $1 AND p.is_online = TRUE
	`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Service) isMember(ctx context.Context, userID, chatID string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chats.members WHERE user_id = $1 AND chat_id = $2)`, userID, chatID).Scan(&ok)
	return ok, err
}

func (s *Service) IsMember(ctx context.Context, userID, chatID string) (bool, error) {
	return s.isMember(ctx, userID, chatID)
}

func (s *Service) memberRole(ctx context.Context, userID, chatID string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `SELECT role FROM chats.members WHERE user_id = $1 AND chat_id = $2`, userID, chatID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}

func (s *Service) peerPublicKey(ctx context.Context, userID, chatID string) (string, error) {
	var key sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT pk.public_key
		FROM chats.members cm
		LEFT JOIN auth.public_keys pk ON pk.user_id = cm.user_id
		WHERE cm.chat_id = $1 AND cm.user_id <> $2
		ORDER BY pk.updated_at DESC NULLS LAST
		LIMIT 1
	`, chatID, userID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !key.Valid {
		return "", nil
	}
	return key.String, nil
}

// applyPeerPrivacy прячет в личном чате то, что собеседник закрыл от
// зрителя (#463, #783, #784): статус и время активности, фото. Время —
// взаимно и с приблизительным вместо скрытого (#791); фото — нет.
func applyPeerPrivacy(chat *Chat, pair privacy.Pair, now time.Time) {
	chat.CanCall = chat.Type == "private" && chat.PeerID != "" && !pair.ViewerToOwner.Blocked && privacy.Decide(pair.Owner, pair.OwnerToViewer, privacy.Calls)
	if view := pair.LastSeen(privacy.ParseLastSeen(chat.PeerLastSeen), now); !view.Exact {
		chat.PeerIsOnline = false
		chat.PeerLastSeen = ""
		chat.PeerLastSeenApprox = view.Approx
	}
	if !privacy.Decide(pair.Owner, pair.OwnerToViewer, privacy.Photo) {
		chat.AvatarURL = ""
	}
}

func scanChats(rows *sql.Rows) ([]Chat, error) {
	var chats []Chat
	for rows.Next() {
		var chat Chat
		var unreadCount int
		var lmID, lmSenderID, lmContent, lmType, lmSender sql.NullString
		var lmEntities MessageEntities
		var peerPrivacy, peerExceptions, viewerPrivacy, viewerExceptions []byte
		var peerBlocksViewer, viewerBlocksPeer bool
		if err := rows.Scan(
			&chat.ID, &chat.Type, &chat.Title, &chat.Description, &chat.AvatarURL,
			&chat.OwnerID, &chat.Role, &chat.IsPinned, &chat.IsArchived, &chat.LastReadAt,
			&chat.CreatedAt, &chat.UpdatedAt, &chat.MemberCount, &chat.LastMessageAt,
			&chat.PeerID, &chat.PeerIsOnline, &chat.PeerLastSeen,
			&unreadCount, &lmID, &lmSenderID, &lmContent, &lmEntities, &lmType, &lmSender,
			&peerPrivacy, &peerBlocksViewer, &peerExceptions,
			&viewerPrivacy, &viewerBlocksPeer, &viewerExceptions, &chat.KeepEmpty, &chat.HideNotificationPreview, &chat.IsMuted, &chat.MutedUntil,
		); err != nil {
			return nil, err
		}
		if chat.Type == "private" {
			chat.IsBlockedByPeer = peerBlocksViewer
			chat.IsPeerBlocked = viewerBlocksPeer
			applyPeerPrivacy(&chat, privacy.Pair{
				Owner:         privacy.Parse(peerPrivacy),
				Viewer:        privacy.Parse(viewerPrivacy),
				OwnerToViewer: privacy.Relation{Blocked: peerBlocksViewer, Exceptions: privacy.ParseExceptions(peerExceptions)},
				ViewerToOwner: privacy.Relation{Blocked: viewerBlocksPeer, Exceptions: privacy.ParseExceptions(viewerExceptions)},
			}, time.Now())
		}
		chat.UnreadCount = unreadCount
		if lmContent.Valid || lmType.Valid {
			chat.LastMessage = &LastMessagePreview{
				ID:         lmID.String,
				Content:    lmContent.String,
				Entities:   lmEntities,
				Type:       lmType.String,
				SenderID:   lmSenderID.String,
				SenderName: lmSender.String,
			}
		}
		chats = append(chats, chat)
	}
	return chats, rows.Err()
}

func (s *Service) ListMessages(ctx context.Context, userID, chatID string, limit, offset int) ([]Message, error) {
	ok, err := s.IsMember(ctx, userID, chatID)
	if err != nil {
		return nil, err
	}
	if !ok {
		var chatExists bool
		err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM chats.chats WHERE id = $1)", chatID).Scan(&chatExists)
		if err != nil {
			return nil, err
		}
		if !chatExists {
			return nil, ErrNotFound
		}
		return nil, ErrForbidden
	}
	// Человек загрузил ленту — пришедшее ему в этот чат доставлено (#657).
	s.markDeliveredOnLoad(ctx, userID, chatID)

	rows, err := s.db.QueryContext(ctx, `
				SELECT *
		FROM (
		SELECT m.id::text, m.chat_id::text, m.sender_id::text,
		       COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(up.avatar_url, ''),
		       m.content, m.entities, m.type, m.reply_to::text, m.metadata,
		       (p.message_id IS NOT NULL), m.updated_at > m.created_at,
		       m.created_at::text, m.updated_at::text, m.deleted_at::text, EXISTS(SELECT 1 FROM messages.personal_pins pp WHERE pp.message_id = m.id AND pp.user_id = $4)
		FROM messages.messages m
		LEFT JOIN auth.users au ON au.id = m.sender_id
		LEFT JOIN users.profiles up ON up.user_id = m.sender_id
		LEFT JOIN messages.pins p ON p.message_id = m.id
		WHERE m.chat_id = $1 AND m.deleted_at IS NULL
		  AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $4)
		    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                WHERE hist.user_id = $4 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
		ORDER BY m.created_at DESC
		LIMIT $2 OFFSET $3
		) recent_messages
		ORDER BY created_at ASC
	`, chatID, limit, offset, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateMessagesReactions(ctx, userID, messages); err != nil {
		return nil, err
	}
	if err := s.hydrateMessagesFields(ctx, userID, messages); err != nil {
		return nil, err
	}
	if err := s.hydrateMessagesReceipts(ctx, userID, messages); err != nil {
		return nil, err
	}
	return messages, s.hideMessageListPhotos(ctx, userID, messages)
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	var messages []Message
	for rows.Next() {
		var msg Message
		var metadataBytes []byte
		var replyTo sql.NullString
		var deletedAt sql.NullString
		if err := rows.Scan(
			&msg.ID, &msg.ChatID, &msg.SenderID,
			&msg.SenderName, &msg.SenderAvatar,
			&msg.Content, &msg.Entities, &msg.Type, &replyTo, &metadataBytes,
			&msg.IsPinned, &msg.IsEdited,
			&msg.CreatedAt, &msg.UpdatedAt, &deletedAt, &msg.IsPersonalPinned,
		); err != nil {
			return nil, err
		}
		msg.IsChatPinned = msg.IsPinned
		if replyTo.Valid {
			msg.ReplyTo = &replyTo.String
		}
		if deletedAt.Valid {
			msg.DeletedAt = &deletedAt.String
		}
		if metadataBytes != nil {
			if err := json.Unmarshal(metadataBytes, &msg.Metadata); err != nil {
				return nil, err
			}
		}
		messages = append(messages, msg)
	}
	return messages, rows.Err()
}

// sendPermissionQuery — может ли участник писать в чат: роль, заглушение и
// блокировка собеседником по личному чату (#760).
const sendPermissionQuery = `
		SELECT cm.role,
		       (
		         COALESCE(u.is_muted AND (u.muted_until IS NULL OR u.muted_until > NOW()), false) OR
		         (cm.muted_at IS NOT NULL AND (cm.muted_until IS NULL OR cm.muted_until > NOW()))
		       ),
		       -- Собеседник по личному чату заблокировал отправителя (#760).
		       EXISTS(
		         SELECT 1
		         FROM chats.members peer
		         JOIN users.blocked_users b ON b.user_id = peer.user_id AND b.blocked_user_id = cm.user_id
		         WHERE peer.chat_id = cm.chat_id AND peer.user_id <> cm.user_id AND c.type = 'private'
		       ),
		       c.type
		FROM chats.members cm
		JOIN auth.users u ON u.id = cm.user_id
		JOIN chats.chats c ON c.id = cm.chat_id
		WHERE cm.chat_id = $1 AND cm.user_id = $2
	`

// OutgoingMessage — одно сообщение из отправки: уже проверенное
// обработчиком, с готовыми metadata (файл, пересылка).
type OutgoingMessage struct {
	Content  string
	Entities MessageEntities
	Type     string
	ReplyTo  *string
	Metadata map[string]any
}

// MessageItemError — ошибка конкретного сообщения из пачки: клиенту
// отвечают его номером, чтобы было видно, что именно не так (#808).
type MessageItemError struct {
	Index int
	Err   error
}

func (e *MessageItemError) Error() string {
	return fmt.Sprintf("message %d: %v", e.Index, e.Err)
}

func (e *MessageItemError) Unwrap() error { return e.Err }

// SendMessages записывает пачку сообщений в чат (#808). Одно сообщение —
// та же пачка из одного: путь записи один.
//
// Всё или ничего: сообщения пишутся одной транзакцией, и если хоть одно
// не прошло (ответ на чужое или удалённое сообщение), не записывается ни
// одно. Порядок — как в пачке: время создания внутри транзакции у всех
// строк одно и то же, поэтому к нему добавляется номер сообщения в
// микросекундах, иначе лента перемешала бы пачку. События уходят после
// коммита, по одному на сообщение, в том же порядке.
func (s *Service) SendMessages(ctx context.Context, userID, chatID string, outgoing []OutgoingMessage) ([]Message, error) {
	if len(outgoing) == 0 {
		return nil, ErrInvalidInput
	}

	// Сначала вход, потом база: отклонённая пачка не делает ни одного запроса.
	contents := make([]string, len(outgoing))
	entitiesJSON := make([][]byte, len(outgoing))
	metadataJSON := make([][]byte, len(outgoing))
	replies := make([]sql.NullString, len(outgoing))

	for i, out := range outgoing {
		// Содержимое хранится как прислано: показывать его безопасно —
		// забота клиента, а экранирование при записи портило текст и
		// сдвигало диапазоны форматирования (#326, #656).
		if err := validateMessageEntities(out.Content, out.Entities); err != nil {
			return nil, &MessageItemError{Index: i, Err: err}
		}
		if out.Type == "sticker" && (out.Content != "" || len(out.Entities) != 0) {
			return nil, &MessageItemError{Index: i, Err: fmt.Errorf("%w: sticker content and entities must be empty", ErrInvalidInput)}
		}
		contents[i] = out.Content

		var err error
		entitiesJSON[i], err = json.Marshal(out.Entities)
		if err != nil {
			return nil, err
		}

		metadataJSON[i], err = json.Marshal(out.Metadata)
		if err != nil {
			return nil, err
		}

		if out.ReplyTo != nil && *out.ReplyTo != "" {
			if err := validate.Var(*out.ReplyTo, "uuid"); err != nil {
				return nil, &MessageItemError{Index: i, Err: fmt.Errorf("%w: replyTo must be a UUID", ErrInvalidInput)}
			}
			replies[i] = sql.NullString{String: *out.ReplyTo, Valid: true}
		}
	}

	var role string
	var isMuted sql.NullBool
	var blockedByPeer bool
	var chatType string
	err := s.db.QueryRowContext(ctx, sendPermissionQuery, chatID, userID).Scan(&role, &isMuted, &blockedByPeer, &chatType)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrForbidden
		}
		return nil, err
	}

	if isMuted.Valid && isMuted.Bool {
		return nil, ErrMemberMuted
	}
	// Ни в базу, ни в рассылку: заблокировавший его не получит.
	if blockedByPeer {
		return nil, ErrBlockedByUser
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	msgs := make([]Message, len(outgoing))

	for i, out := range outgoing {
		if replies[i].Valid {
			var replyID string
			err = tx.QueryRowContext(ctx, `
        SELECT id::text
        FROM messages.messages
        WHERE id = $1
          AND chat_id = $2
          AND deleted_at IS NULL
        FOR SHARE
    `, replies[i].String, chatID).Scan(&replyID)

			if errors.Is(err, sql.ErrNoRows) {
				return nil, &MessageItemError{Index: i, Err: ErrNotFound}
			}
			if err != nil {
				return nil, err
			}
		}

		msg := &msgs[i]
		var replyToStr sql.NullString
		var deletedAt sql.NullString
		var metadataBytes []byte

		err = tx.QueryRowContext(ctx, `
		WITH inserted AS (
			INSERT INTO messages.messages (chat_id, sender_id, content, type, reply_to, metadata, created_at, entities, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW() + $7::int * interval '1 microsecond', $8, NOW() + $7::int * interval '1 microsecond')
			RETURNING *
		)
		SELECT m.id::text, m.chat_id::text, m.sender_id::text,
		       COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(up.avatar_url, ''),
		       m.content, m.entities, m.type, m.reply_to::text, m.metadata,
		       FALSE, FALSE,
		       m.created_at::text, m.updated_at::text, m.deleted_at::text
		FROM inserted m
		LEFT JOIN auth.users au ON au.id = m.sender_id
		LEFT JOIN users.profiles up ON up.user_id = m.sender_id
	`, chatID, userID, contents[i], out.Type, replies[i], metadataJSON[i], i, entitiesJSON[i]).Scan(
			&msg.ID, &msg.ChatID, &msg.SenderID,
			&msg.SenderName, &msg.SenderAvatar,
			&msg.Content, &msg.Entities, &msg.Type, &replyToStr, &metadataBytes,
			&msg.IsPinned, &msg.IsEdited,
			&msg.CreatedAt, &msg.UpdatedAt, &deletedAt)

		if err != nil {
			return nil, err
		}

		if mediaURL, ok := out.Metadata["mediaUrl"].(string); ok && out.Type != "sticker" {
			uploadID, valid := mediarefs.UploadIDFromURL(mediaURL)
			if !valid {
				return nil, ErrInvalidInput
			}
			if err := mediarefs.Add(ctx, tx, mediarefs.Ref{Kind: mediarefs.Message, UploadID: uploadID, MessageID: msg.ID, ChatID: chatID}); err != nil {
				return nil, err
			}
		}

		if replyToStr.Valid {
			msg.ReplyTo = &replyToStr.String
		}

		if deletedAt.Valid {
			msg.DeletedAt = &deletedAt.String
		}

		if metadataBytes != nil {
			if err := json.Unmarshal(metadataBytes, &msg.Metadata); err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	for i := range msgs {
		if err := s.hydrateMessageFields(ctx, userID, &msgs[i]); err != nil {
			return nil, err
		}
	}

	if s.ws != nil {
		for i := range msgs {
			payload, _ := json.Marshal(map[string]any{
				"type":    "new_message",
				"chatId":  chatID,
				"message": forBroadcast(&msgs[i]),
			})
			// В self-chat других участников нет, поэтому исключение владельца
			// одновременно не даёт его устройствам показать уведомление о
			// собственном сообщении.
			s.ws.BroadcastToChat(chatID, payload, userID)
		}
		// Ушло в открытые сокеты получателей — доставлено (#657); автор
		// видит это уже в ответе на отправку, а не только по событию.
		ids := make([]string, len(msgs))
		for i := range msgs {
			ids[i] = msgs[i].ID
		}
		if s.markDeliveredOnSend(ctx, chatID, userID, ids) {
			if err := s.hydrateMessagesReceipts(ctx, userID, msgs); err != nil {
				slog.WarnContext(ctx, "load receipts after send failed", "error", err)
			}
		}
	}
	// Push — один на отправку, а не на каждое сообщение пачки: они всё
	// равно сворачиваются в одно уведомление чата.
	if chatType != "self" {
		s.notifyMessage(chatID, userID)
	}

	return msgs, nil
}

func (s *Service) EditMessage(ctx context.Context, userID, messageID, content string, entities MessageEntities) (Message, error) {
	if err := validateMessageEntities(content, entities); err != nil {
		return Message{}, err
	}
	entitiesJSON, err := json.Marshal(entities)
	if err != nil {
		return Message{}, err
	}

	var msg Message
	var replyToStr sql.NullString
	var deletedAt sql.NullString
	var metadataBytes []byte
	var msgType string

	// Require the sender to still be a chat member both when validating
	// the message type and when applying the update.
	err = s.db.QueryRowContext(ctx, `
		SELECT m.type
		FROM messages.messages m
		JOIN chats.members cm
		ON cm.chat_id = m.chat_id
		AND cm.user_id = $2
		WHERE m.id = $1
		AND m.sender_id = $2
		AND m.deleted_at IS NULL`,
		messageID, userID,
	).Scan(&msgType)

	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}

	if err != nil {
		return Message{}, err
	}

	if msgType == "sticker" {
		return Message{}, ErrStickerCannotBeEdited
	}

	if msgType == "text" && strings.TrimSpace(content) == "" {
		return Message{}, ErrInvalidInput
	}

	err = s.db.QueryRowContext(ctx, `
		WITH updated AS (
			UPDATE messages.messages AS m
			SET content = $1, entities = $4, updated_at = GREATEST(clock_timestamp(), m.created_at + interval '1 microsecond', m.updated_at + interval '1 microsecond')
			FROM chats.members AS cm
			WHERE m.id = $2 AND m.sender_id = $3 AND m.deleted_at IS NULL
			  AND cm.chat_id = m.chat_id AND cm.user_id = $3
			RETURNING m.*
		)
		SELECT u.id::text, u.chat_id::text, u.sender_id::text,
		       COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(up.avatar_url, ''),
		       u.content, u.entities, u.type, u.reply_to::text, u.metadata,
		       (p.message_id IS NOT NULL), u.updated_at > u.created_at,
		       u.created_at::text, u.updated_at::text, u.deleted_at::text, EXISTS(SELECT 1 FROM messages.personal_pins pp WHERE pp.message_id = u.id AND pp.user_id = $3)
		FROM updated u
		LEFT JOIN auth.users au ON au.id = u.sender_id
		LEFT JOIN users.profiles up ON up.user_id = u.sender_id
		LEFT JOIN messages.pins p ON p.message_id = u.id
	`, content, messageID, userID, entitiesJSON).Scan(
		&msg.ID, &msg.ChatID, &msg.SenderID,
		&msg.SenderName, &msg.SenderAvatar,
		&msg.Content, &msg.Entities, &msg.Type, &replyToStr, &metadataBytes,
		&msg.IsPinned, &msg.IsEdited,
		&msg.CreatedAt, &msg.UpdatedAt, &deletedAt, &msg.IsPersonalPinned)

	msg.IsChatPinned = msg.IsPinned
	if err == sql.ErrNoRows {
		return Message{}, ErrNotFound
	}

	if err != nil {
		return Message{}, err
	}

	if replyToStr.Valid {
		msg.ReplyTo = &replyToStr.String
	}

	if deletedAt.Valid {
		msg.DeletedAt = &deletedAt.String
	}

	if metadataBytes != nil {
		if err := json.Unmarshal(metadataBytes, &msg.Metadata); err != nil {
			return Message{}, err
		}
	}

	if err := s.hydrateMessageFields(ctx, userID, &msg); err != nil {
		return Message{}, err
	}

	if s.ws != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":      "message_edited",
			"isEdited":  msg.IsEdited,
			"chatId":    msg.ChatID,
			"messageId": msg.ID,
			"content":   msg.Content,
			"entities":  msg.Entities,
			"updatedAt": msg.UpdatedAt,
		})
		s.ws.BroadcastToChat(msg.ChatID, payload, userID)
	}

	return msg, s.hideSenderPhotos(ctx, userID, &msg)
}

func (s *Service) DeleteMessage(ctx context.Context, userID, messageID string) (*Message, error) {
	if err := validate.Var(messageID, "required,uuid"); err != nil {
		return nil, ErrInvalidInput
	}

	var chatID string
	var createdAt time.Time
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Require sender to be a current member to prevent deletion after being kicked.
	err = tx.QueryRowContext(ctx, `
		UPDATE messages.messages AS m
		SET deleted_at = NOW()
		FROM chats.members AS cm
		WHERE m.id = $1 AND (m.sender_id = $2 OR cm.role = 'owner' OR (cm.role = 'admin' AND cm.permissions->>'can_delete_messages' = 'true')) AND m.deleted_at IS NULL
		  AND cm.chat_id = m.chat_id AND cm.user_id = $2
		RETURNING m.chat_id::text, m.created_at
	`, messageID, userID).Scan(&chatID, &createdAt)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		exists, existsErr := s.messageExistsForMember(ctx, userID, messageID)
		if existsErr != nil {
			return nil, existsErr
		}
		if exists {
			return nil, ErrForbidden
		}
		return nil, ErrNotFound

	case err != nil:
		return nil, err
	}

	previousMessage, err := s.loadMessageAfterDelete(ctx, tx, userID, chatID, &createdAt, messageID, "")
	if err != nil {
		return nil, err
	}
	lastMessage, err := s.loadMessageAfterDelete(ctx, tx, userID, chatID, nil, messageID, userID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if s.ws != nil {
		payload, _ := json.Marshal(map[string]any{
			"type":            "message_deleted",
			"chatId":          chatID,
			"messageId":       messageID,
			"previousMessage": forBroadcast(previousMessage),
		})
		// Без исключения удалившего: его другие устройства тоже должны
		// убрать сообщение (#840). Своё устройство событие про уже
		// удалённое просто перечитает.
		s.ws.BroadcastToChat(chatID, payload, "")
	}

	return lastMessage, s.hideSenderPhotos(ctx, userID, lastMessage)
}

// loadMessageAfterDelete returns either the newest message before the deleted
// message (when before is non-nil), or the newest remaining message in the chat.
// hiddenFor — чьи скрытые сообщения пропустить (#840); пусто — ничьи: так
// считается соседнее сообщение для рассылки остальным участникам.
func (s *Service) loadMessageAfterDelete(ctx context.Context, tx *sql.Tx, userID, chatID string, before *time.Time, messageID string, hiddenFor string) (*Message, error) {
	var msg Message
	var replyTo sql.NullString
	var metadataBytes, reactionsBytes []byte
	var deletedAt sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT m.id::text, m.chat_id::text, m.sender_id::text,
		       COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(up.avatar_url, ''),
		       m.content, m.entities, m.type, m.reply_to::text, m.metadata,
		       (p.message_id IS NOT NULL), m.updated_at > m.created_at,
		       m.created_at::text, m.updated_at::text, m.deleted_at::text, EXISTS(SELECT 1 FROM messages.personal_pins pp WHERE pp.message_id = m.id AND pp.user_id = $4),
		       COALESCE((
		           SELECT jsonb_agg(jsonb_build_object(
		               'emoji', grouped.emoji,
		               'count', grouped.reaction_count,
		               'myReaction', grouped.my_reaction
		           ) ORDER BY grouped.reaction_count DESC, grouped.emoji)
		           FROM (
		               SELECT r.emoji, COUNT(*) AS reaction_count,
		                      BOOL_OR(r.user_id = $4) AS my_reaction
		               FROM messages.reactions r
		               WHERE r.message_id = m.id
		               GROUP BY r.emoji
		           ) grouped
		       ), '[]'::jsonb)
		FROM messages.messages m
		LEFT JOIN auth.users au ON au.id = m.sender_id
		LEFT JOIN users.profiles up ON up.user_id = m.sender_id
		LEFT JOIN messages.pins p ON p.message_id = m.id
		WHERE m.chat_id = $1
		  AND m.deleted_at IS NULL
		  AND ($2::timestamptz IS NULL OR (m.created_at, m.id) < ($2, $3::uuid))
		  AND ($5::uuid IS NULL OR (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $5)
		    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                WHERE hist.user_id = $5 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at)))
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT 1
	`, chatID, before, messageID, userID, nullableUUID(hiddenFor)).Scan(
		&msg.ID, &msg.ChatID, &msg.SenderID,
		&msg.SenderName, &msg.SenderAvatar,
		&msg.Content, &msg.Entities, &msg.Type, &replyTo, &metadataBytes,
		&msg.IsPinned, &msg.IsEdited,
		&msg.CreatedAt, &msg.UpdatedAt, &deletedAt, &msg.IsPersonalPinned, &reactionsBytes,
	)
	msg.IsChatPinned = msg.IsPinned
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if replyTo.Valid {
		msg.ReplyTo = &replyTo.String
		msg.ReplyToMessageID = msg.ReplyTo
	}
	if err := json.Unmarshal(metadataBytes, &msg.Metadata); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(reactionsBytes, &msg.Reactions); err != nil {
		return nil, err
	}
	msg.SenderFirstName = msg.SenderName
	if err := s.hydrateDeleteMessageFields(ctx, tx, &msg, hiddenFor); err != nil {
		return nil, err
	}
	return &msg, nil
}

func (s *Service) hydrateDeleteMessageFields(ctx context.Context, tx *sql.Tx, msg *Message, hiddenFor string) error {
	normalizeMessageTimes(msg)
	if msg.ReplyTo != nil {
		var preview LastMessagePreview
		err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(up.first_name, au.first_name, au.username, ''), m.id::text, m.content, m.entities, m.type, COALESCE(m.sender_id::text, ''), GREATEST(m.updated_at,m.created_at)::text, m.updated_at > m.created_at
			FROM messages.messages m
			LEFT JOIN auth.users au ON au.id = m.sender_id
			LEFT JOIN users.profiles up ON up.user_id = m.sender_id
			WHERE m.id = $1 AND m.chat_id = $2 AND m.deleted_at IS NULL
			  AND ($3::uuid IS NULL OR (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $3)
			    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
			                WHERE hist.user_id = $3 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at)))
		`, *msg.ReplyTo, msg.ChatID, nullableUUID(hiddenFor)).Scan(&preview.SenderName, &preview.ID, &preview.Content, &preview.Entities, &preview.Type, &preview.SenderID, &preview.UpdatedAt, &preview.IsEdited)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		msg.ReplySenderName = preview.SenderName
		msg.ReplyToSenderName = preview.SenderName
		if err == nil {
			preview.UpdatedAt = canonicalMessageTime(preview.UpdatedAt)
			preview.Reactions = []Reaction{}
			msg.ReplyPreview = &preview
		}
	}
	if forwardedFrom, ok := msg.Metadata["forwardedFrom"].(string); ok && forwardedFrom != "" {
		msg.IsForwarded = true
		if name, ok := msg.Metadata["forwardedSenderName"].(string); ok {
			msg.ForwardedSenderName = name
		}
		if msg.ForwardedSenderName == "" {
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(up.first_name, au.first_name, au.username, '')
				FROM messages.messages m
				LEFT JOIN auth.users au ON au.id = m.sender_id
				LEFT JOIN users.profiles up ON up.user_id = m.sender_id
				WHERE m.id::text = $1
			`, forwardedFrom).Scan(&msg.ForwardedSenderName)
		}
	}
	return nil
}

func (s *Service) messageExistsForMember(ctx context.Context, userID, messageID string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM messages.messages m
			JOIN chats.members cm ON cm.chat_id = m.chat_id AND cm.user_id = $2
			WHERE m.id = $1 AND m.deleted_at IS NULL
		)
	`, messageID, userID).Scan(&exists)
	return exists, err
}

func (s *Service) getMessage(ctx context.Context, chat_id, messageID string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1
	 FROM messages.messages WHERE id = $2
	AND chat_id = $1 AND deleted_at IS NULL)`, chat_id, messageID).Scan(&exists)

	if err != nil {
		return exists, err
	}

	return exists, nil
}

// ForwardSource — чем пересланное сообщение ссылается на оригинал (#169, #785).
type ForwardSource struct {
	// MessageID — исходное сообщение. Пусто, если автор оригинала запретил
	// пересылающему ссылку на себя (правило «Пересылка»): тогда остаётся
	// только имя.
	MessageID  string
	SenderName string
	// SenderID — автор оригинала; пусто вместе с MessageID.
	SenderID string
}

// Apply записывает источник в метаданные нового сообщения. Прежние ключи
// пересылки стираются: копия пересланного не должна их унаследовать.
func (f ForwardSource) Apply(metadata map[string]any) {
	delete(metadata, "forwardedFrom")
	delete(metadata, "forwardedHidden")
	delete(metadata, "forwardedSenderId")
	metadata["forwardedSenderName"] = f.SenderName
	if f.MessageID != "" {
		metadata["forwardedFrom"] = f.MessageID
		if f.SenderID != "" {
			metadata["forwardedSenderId"] = f.SenderID
		}
	} else {
		metadata["forwardedHidden"] = true
	}
}

// ForwardOrigin решает, как пересылаемое userID сообщение сошлётся на
// оригинал. Клиент присылает forwardedFrom в зашифрованной пересылке, и
// сервер проверяет, что отправитель видит это сообщение; имя и автора
// берёт сам, не из запроса.
//
// Пересылка пересланного ссылается на первоисточник. Ссылку разрешает
// правило «Пересылка» автора первоисточника — с блокировкой и исключениями;
// при запрете остаётся только имя. Решение принимается один раз, при
// пересылке, и дальше не зависит от того, кто читает: скрытый источник
// остаётся скрытым и при следующих пересылках.
func (s *Service) ForwardOrigin(ctx context.Context, userID, messageID string) (ForwardSource, error) {
	if err := validate.Var(messageID, "required,uuid"); err != nil {
		return ForwardSource{}, ErrInvalidInput
	}

	var chatID, senderID, senderName string
	var metadataBytes []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT m.chat_id::text, COALESCE(up.first_name, au.first_name, au.username, ''), m.sender_id::text, m.metadata
		FROM messages.messages m
		LEFT JOIN auth.users au ON au.id = m.sender_id
		LEFT JOIN users.profiles up ON up.user_id = m.sender_id
		WHERE m.id = $1 AND m.deleted_at IS NULL
		  AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $2)
		    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                WHERE hist.user_id = $2 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
	`, messageID, userID).Scan(&chatID, &senderName, &senderID, &metadataBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return ForwardSource{}, ErrNotFound
	}
	if err != nil {
		return ForwardSource{}, err
	}

	ok, err := s.isMember(ctx, userID, chatID)
	if err != nil {
		return ForwardSource{}, err
	}
	if !ok {
		return ForwardSource{}, ErrNotFound
	}

	var metadata map[string]any
	if len(metadataBytes) > 0 {
		if err := json.Unmarshal(metadataBytes, &metadata); err != nil {
			return ForwardSource{}, err
		}
	}
	return s.forwardSource(ctx, userID, messageID, senderID, senderName, metadata)
}

// forwardSource — решение для уже загруженного сообщения, которое userID
// вправе видеть.
func (s *Service) forwardSource(ctx context.Context, userID, messageID, senderID, senderName string, metadata map[string]any) (ForwardSource, error) {
	source := ForwardSource{MessageID: messageID, SenderName: senderName}
	authorID := senderID
	if hidden, _ := metadata["forwardedHidden"].(bool); hidden {
		name, _ := metadata["forwardedSenderName"].(string)
		return ForwardSource{SenderName: name}, nil
	}
	if origin, _ := metadata["forwardedFrom"].(string); origin != "" {
		source.MessageID = origin
		source.SenderName, _ = metadata["forwardedSenderName"].(string)
		// Автор первоисточника; удалённое сообщение тоже помнит автора.
		if validate.Var(origin, "uuid") != nil {
			return ForwardSource{SenderName: source.SenderName}, nil
		}
		err := s.db.QueryRowContext(ctx, `SELECT sender_id::text FROM messages.messages WHERE id = $1`, origin).Scan(&authorID)
		if errors.Is(err, sql.ErrNoRows) {
			// Автора не узнать — ссылку не даём.
			return ForwardSource{SenderName: source.SenderName}, nil
		}
		if err != nil {
			return ForwardSource{}, err
		}
	}

	allowed, err := privacy.Allowed(ctx, s.db, authorID, userID, privacy.Forwards)
	if err != nil {
		return ForwardSource{}, err
	}
	if !allowed {
		return ForwardSource{SenderName: source.SenderName}, nil
	}
	source.SenderID = authorID
	return source, nil
}

// Reaction types.

type Reaction struct {
	Emoji      string `json:"emoji"`
	Count      int    `json:"count"`
	MyReaction bool   `json:"myReaction"`
}

// ReactionStatus represents the outcome of a reaction toggle operation.
// It is returned only when the operation succeeds (error == nil).
type ReactionStatus string

const (
	// StatusAdded indicates that a new reaction was successfully inserted
	// for the user and message.
	StatusAdded ReactionStatus = "added"

	// StatusRemoved indicates that an existing reaction was successfully
	// deleted (the user toggled off the same emoji).
	StatusRemoved ReactionStatus = "removed"

	// StatusReplaced indicates that the user changed their reaction from
	// one emoji to another (update of the existing record).
	StatusReplaced ReactionStatus = "replaced"
)

// ReactionResponse – reaction without myReaction flag for WebSocket payload
type ReactionResponse struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
}

// ChangeResponse – information about the reaction change
type ChangeResponse struct {
	Action        string  `json:"action"`        // "added", "removed", "replaced"
	Emoji         *string `json:"emoji"`         // current emoji (nil if removed)
	PreviousEmoji *string `json:"previousEmoji"` // previous emoji (nil if none)
}

func (s *Service) ListReactions(ctx context.Context, userID, messageID string) ([]Reaction, error) {
	var chatID string

	if err := validate.Var(messageID, "required,uuid"); err != nil {
		return nil, ErrInvalidInput
	}

	err := s.db.QueryRowContext(ctx,
		`SELECT m.chat_id::text FROM messages.messages m WHERE m.id = $1 AND m.deleted_at IS NULL AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $2)
		  AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		              WHERE hist.user_id = $2 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))`,
		messageID, userID,
	).Scan(&chatID)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	isMember, err := s.isMember(ctx, userID, chatID)
	if err != nil {
		return nil, err
	}
	if !isMember {
		return nil, ErrForbidden
	}

	return s.listReactionsInternal(ctx, s.db, messageID, userID)
}

// Querier is an interface implemented by both *sql.DB and *sql.Tx, allowing
// the same query helper to run either standalone or inside a transaction.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
}

// listReactionsInternal runs the aggregation query against any Querier
// (either *sql.DB or *sql.Tx), so the same helper can be reused inside a
// transaction — this is required by ToggleReaction, which must read the
// post-mutation aggregate under the same lock.
//
// The query groups reactions by emoji and, for each group, reports whether
// the requesting user has reacted with that emoji via bool_or. Ordering by
// count descending puts the most popular reactions first.
func (s *Service) listReactionsInternal(ctx context.Context, q Querier, messageID, userID string) ([]Reaction, error) {
	const method = "listReactionsInternal"

	rows, err := q.QueryContext(ctx, `
		SELECT emoji, COUNT(*) AS cnt, bool_or(user_id = $2) AS my_reaction
		FROM messages.reactions
		WHERE message_id = $1
		GROUP BY emoji
		ORDER BY cnt DESC
	`, messageID, userID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to query reactions",
			"layer", "service",
			"method", method,
			"message_id", messageID,
			"user_id", userID,
			"error", err,
		)
		return nil, err
	}
	defer rows.Close()

	result := make([]Reaction, 0)
	for rows.Next() {
		var r Reaction
		if err := rows.Scan(&r.Emoji, &r.Count, &r.MyReaction); err != nil {
			slog.ErrorContext(ctx, "failed to scan reaction row",
				"layer", "service",
				"method", method,
				"message_id", messageID,
				"user_id", userID,
				"error", err,
			)
			return nil, err
		}
		result = append(result, r)
	}

	// rows.Err() catches errors that surface after iteration finishes,
	// such as a dropped connection or a mid-stream decode failure.
	if err := rows.Err(); err != nil {
		slog.ErrorContext(ctx, "error iterating reaction rows",
			"layer", "service",
			"method", method,
			"message_id", messageID,
			"user_id", userID,
			"error", err,
		)
		return nil, err
	}

	if result == nil {
		result = []Reaction{}
	}

	return result, nil
}

// isMemberWithQuerier checks chat membership using any Querier (either
// *sql.DB or *sql.Tx). Running it inside a transaction keeps the membership
// check consistent with the rest of the operation — a user removed from the
// chat mid-request cannot slip through.
func (s *Service) isMemberWithQuerier(ctx context.Context, q Querier, userID, chatID string) (bool, error) {
	const method = "isMemberWithQuerier"

	var exists bool
	err := q.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM chats.members WHERE user_id = $1 AND chat_id = $2)`,
		userID, chatID,
	).Scan(&exists)
	if err != nil {
		slog.ErrorContext(ctx, "failed to check chat membership",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return false, err
	}
	return exists, nil
}

// ToggleReaction adds, removes, or replaces a user's reaction on a message.
// Toggle semantics:
//   - no reaction yet      → INSERT  (StatusAdded)
//   - same reaction        → DELETE  (StatusRemoved)
//   - different reaction   → UPDATE  (StatusReplaced)
//
// Returns the operation status, the user's current emoji (empty string if
// the reaction was removed), the aggregated reaction list for the message
// (with the myReaction flag), and an error.
//
// Message existence and membership checks are all performed inside a single
// transaction under an advisory lock on the (message_id, user_id) pair, so
// that concurrent toggles by the same user cannot race.
func (s *Service) ToggleReaction(ctx context.Context, userID, messageID, emoji string) (ReactionStatus, string, []Reaction, error) {
	return s.writeReaction(ctx, userID, messageID, &emoji, true)
}

// SetReaction sets the desired state. Nil removes the reaction idempotently.
func (s *Service) SetReaction(ctx context.Context, userID, messageID string, emoji *string) (ReactionStatus, string, []Reaction, error) {
	return s.writeReaction(ctx, userID, messageID, emoji, false)
}

func (s *Service) writeReaction(ctx context.Context, userID, messageID string, desired *string, toggle bool) (ReactionStatus, string, []Reaction, error) {
	const method = "writeReaction"
	emoji := ""
	if desired != nil {
		canonical, err := canonicalReactionEmoji(*desired)
		if err != nil {
			return "", "", nil, err
		}
		emoji = canonical
	}

	// READ COMMITTED is enough here: serialization of concurrent toggles
	// is provided by the advisory lock, not by the isolation level.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		slog.ErrorContext(ctx, "failed to begin transaction",
			"layer", "service",
			"method", method,
			"error", err,
		)
		return "", "", nil, fmt.Errorf("begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	// chatID is needed both for the membership check and for the WS
	// broadcast. It is read inside the transaction so that it does not
	// drift away from the subsequent locking.
	var chatID string
	err = tx.QueryRowContext(ctx,
		`SELECT m.chat_id::text FROM messages.messages m WHERE m.id = $1 AND m.deleted_at IS NULL AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $2)
		  AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		              WHERE hist.user_id = $2 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))`,
		messageID, userID,
	).Scan(&chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil, ErrNotFound
	}
	if err != nil {
		slog.ErrorContext(ctx, "failed to load chat id",
			"layer", "service",
			"method", method,
			"message_id", messageID,
			"error", err,
		)
		return "", "", nil, fmt.Errorf("get chatID: %w", err)
	}

	if ok, err := s.isMemberWithQuerier(ctx, tx, userID, chatID); err != nil {
		slog.ErrorContext(ctx, "failed to check membership",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return "", "", nil, fmt.Errorf("check membership: %w", err)
	} else if !ok {
		slog.WarnContext(ctx, "user is not a member of the chat",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
		)
		return "", "", nil, ErrForbidden
	}

	// The advisory lock serializes concurrent toggles by the same user on
	// the same message. It is released automatically when the tx ends.
	if _, err := tx.ExecContext(ctx,
		`SELECT pg_advisory_xact_lock($1)`,
		getAdvisoryKey(messageID, userID),
	); err != nil {
		slog.ErrorContext(ctx, "failed to acquire advisory lock",
			"layer", "service",
			"method", method,
			"message_id", messageID,
			"user_id", userID,
			"error", err,
		)
		return "", "", nil, fmt.Errorf("acquire lock: %w", err)
	}

	// With the lock held, reading the current reaction is safe.
	var currentEmoji string
	err = tx.QueryRowContext(ctx,
		`SELECT emoji FROM messages.reactions
		 WHERE message_id = $1 AND user_id = $2`,
		messageID, userID,
	).Scan(&currentEmoji)

	hasCurrent := true
	if errors.Is(err, sql.ErrNoRows) {
		hasCurrent = false
	} else if err != nil {
		slog.ErrorContext(ctx, "failed to read current reaction",
			"layer", "service",
			"method", method,
			"message_id", messageID,
			"user_id", userID,
			"error", err,
		)
		return "", "", nil, fmt.Errorf("get current reaction: %w", err)
	}

	var previousEmoji *string
	if hasCurrent {
		prev := currentEmoji
		previousEmoji = &prev
	}

	var status ReactionStatus
	changed := true
	switch {
	case !toggle && !hasCurrent && emoji == "":
		status = StatusRemoved
		changed = false
	case !toggle && hasCurrent && currentEmoji == emoji:
		status = StatusAdded
		changed = false
	case !hasCurrent:
		result, execErr := tx.ExecContext(ctx,
			`INSERT INTO messages.reactions (message_id, user_id, emoji)
			 VALUES ($1, $2, $3)`,
			messageID, userID, emoji,
		)
		if execErr != nil {
			slog.ErrorContext(ctx, "insert reaction failed",
				"layer", "service",
				"method", method,
				"message_id", messageID,
				"user_id", userID,
				"error", execErr,
			)
			return "", "", nil, fmt.Errorf("insert reaction: %w", execErr)
		}
		if err := requireOneAffectedRow(result, "insert reaction"); err != nil {
			return "", "", nil, err
		}
		currentEmoji = emoji
		status = StatusAdded

	case emoji == "" || (toggle && currentEmoji == emoji):
		result, execErr := tx.ExecContext(ctx,
			`DELETE FROM messages.reactions
			 WHERE message_id = $1 AND user_id = $2`,
			messageID, userID,
		)
		if execErr != nil {
			slog.ErrorContext(ctx, "delete reaction failed",
				"layer", "service",
				"method", method,
				"message_id", messageID,
				"user_id", userID,
				"error", execErr,
			)
			return "", "", nil, fmt.Errorf("delete reaction: %w", execErr)
		}
		if err := requireOneAffectedRow(result, "delete reaction"); err != nil {
			return "", "", nil, err
		}
		currentEmoji = ""
		status = StatusRemoved

	default:
		result, execErr := tx.ExecContext(ctx,
			`UPDATE messages.reactions SET emoji = $1
			 WHERE message_id = $2 AND user_id = $3`,
			emoji, messageID, userID,
		)
		if execErr != nil {
			slog.ErrorContext(ctx, "update reaction failed",
				"layer", "service",
				"method", method,
				"message_id", messageID,
				"user_id", userID,
				"error", execErr,
			)
			return "", "", nil, fmt.Errorf("update reaction: %w", execErr)
		}
		if err := requireOneAffectedRow(result, "update reaction"); err != nil {
			return "", "", nil, err
		}
		currentEmoji = emoji
		status = StatusReplaced
	}

	reactions, err := s.listReactionsInternal(ctx, tx, messageID, userID)
	if err != nil {
		return "", "", nil, fmt.Errorf("get aggregates: %w", err)
	}

	if err = tx.Commit(); err != nil {
		slog.ErrorContext(ctx, "failed to commit transaction",
			"layer", "service",
			"method", method,
			"error", err,
		)
		return "", "", nil, fmt.Errorf("commit transaction: %w", err)
	}
	committed = true

	// The WS notification is sent after the commit: if the broadcast
	// fails, the transaction still remains consistent.
	if changed && s.ws != nil {
		change := ChangeResponse{Action: string(status)}
		switch status {
		case StatusAdded:
			change.Emoji = &emoji
		case StatusRemoved:
			change.PreviousEmoji = previousEmoji
		case StatusReplaced:
			change.Emoji = &emoji
			change.PreviousEmoji = previousEmoji
		}

		// myReaction must not leak into the broadcast — the flag depends
		// on the recipient and is computed on their side.
		reactionResponses := make([]ReactionResponse, len(reactions))
		for i, r := range reactions {
			reactionResponses[i] = ReactionResponse{
				Emoji: r.Emoji,
				Count: r.Count,
			}
		}

		payload, err := json.Marshal(map[string]any{
			"type":      "reaction_updated",
			"chatId":    chatID,
			"messageId": messageID,
			"actorId":   userID,
			"change":    change,
			"reactions": reactionResponses,
		})
		if err != nil {
			slog.ErrorContext(ctx, "failed to marshal reaction payload",
				"layer", "service",
				"method", method,
				"chat_id", chatID,
				"message_id", messageID,
				"error", err,
			)
		} else {
			s.ws.BroadcastToChat(chatID, payload, "")
		}
	}

	return status, currentEmoji, reactions, nil
}

func requireOneAffectedRow(result sql.Result, operation string) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s rows affected: %w", operation, err)
	}
	if affected != 1 {
		return fmt.Errorf("%s: expected 1 affected row, got %d", operation, affected)
	}
	return nil
}

// getAdvisoryKey generates a 64-bit key for advisory lock from messageID and userID
func getAdvisoryKey(messageID, userID string) int64 {
	// Combine both IDs into a single string and hash to 64-bit
	// Using FNV-1a 64-bit hash for good distribution and low collision rate
	h := fnv.New64a()
	h.Write([]byte(messageID))
	h.Write([]byte(":"))
	h.Write([]byte(userID))

	// FNV-1a returns uint64, convert to int64
	// PostgreSQL advisory locks work with signed 64-bit integers
	return int64(h.Sum64())
}

// ReactionAuthor is the minimal public profile of a reaction author.
// The avatar is hidden if the author restricted photo visibility
// or blocked the viewer; name and username remain visible as part of the
// chat-member profile.
type ReactionAuthor struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

// ReactionAuthorsPage is a page of authors for a single reaction.
// Total is the overall number of reactions with this emoji on the message;
// it matches Reaction.Count in the aggregate and does not depend on the page.
type ReactionAuthorsPage struct {
	Emoji      string           `json:"emoji"`
	Total      int              `json:"total"`
	Users      []ReactionAuthor `json:"users"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

const (
	reactionAuthorsDefaultLimit = 50
	reactionAuthorsMaxLimit     = 100
)

// reactionAuthorsCursor is the opaque keyset-pagination cursor payload.
// Field names are short to keep the encoded cursor compact.
type reactionAuthorsCursor struct {
	CreatedAt string `json:"ca"`
	UserID    string `json:"uid"`
}

// encodeReactionAuthorsCursor serializes the (createdAt, userID) keyset
// position into a URL-safe base64 string. Marshaling cannot fail for this
// fixed-shape struct, so the error is intentionally ignored.
func encodeReactionAuthorsCursor(createdAt, userID string) string {
	raw, _ := json.Marshal(reactionAuthorsCursor{CreatedAt: createdAt, UserID: userID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeReactionAuthorsCursor parses an opaque cursor back into its
// (createdAt, userID) components. Any malformed input is reported as
// ErrInvalidInput so callers can map it to a 400 response without
// leaking decoding details.
func decodeReactionAuthorsCursor(cursor string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", ErrInvalidInput
	}
	var c reactionAuthorsCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return time.Time{}, "", ErrInvalidInput
	}
	t, err := time.Parse(time.RFC3339Nano, c.CreatedAt)
	if err != nil {
		return time.Time{}, "", ErrInvalidInput
	}
	if validate.Var(c.UserID, "required,uuid") != nil {
		return time.Time{}, "", ErrInvalidInput
	}
	return t, c.UserID, nil
}

// ListReactionAuthors returns a page of authors for a single reaction on a message.
//
// Ordering is stable: (created_at DESC, user_id DESC). The cursor resumes
// the scan exactly after the last item of the previous page. Total is the
// overall counter of reactions with this emoji (== Reaction.Count from the
// aggregate).
//
// Access: the message exists, is not deleted, and is not hidden,
// and the viewer is a current member of the chat. Otherwise
// ErrNotFound / ErrForbidden.
//
// Everything the page needs is fetched with two queries inside a single
// REPEATABLE READ transaction: access+total and the page itself. Reading
// both in one snapshot keeps total consistent with the page under
// concurrent reaction writes. There is no N+1.
func (s *Service) ListReactionAuthors(
	ctx context.Context,
	viewerID, messageID, emoji, cursor string,
	limit int,
) (ReactionAuthorsPage, error) {
	// Validate identifiers early so downstream queries only see well-formed input.
	if validate.Var(messageID, "required,uuid") != nil {
		return ReactionAuthorsPage{}, ErrInvalidInput
	}
	if validate.Var(viewerID, "required,uuid") != nil {
		return ReactionAuthorsPage{}, ErrInvalidInput
	}
	// Author queries may address legacy reactions: empty, too long, or markup-breaking
	// characters → ErrInvalidInput.
	if emoji == "" || len(emoji) > 64 || strings.ContainsAny(emoji, "<>\"'&/\\") {
		return ReactionAuthorsPage{}, ErrInvalidInput
	}
	// Clamp limit to the safe range; zero/negative means "use default".
	if limit <= 0 {
		limit = reactionAuthorsDefaultLimit
	}
	if limit > reactionAuthorsMaxLimit {
		limit = reactionAuthorsMaxLimit
	}

	// Decode the keyset cursor, if any, into typed bounds for the query.
	var (
		cursorTime   *time.Time
		cursorUserID *string
	)
	if cursor != "" {
		t, uid, err := decodeReactionAuthorsCursor(cursor)
		if err != nil {
			return ReactionAuthorsPage{}, err
		}
		cursorTime = &t
		cursorUserID = &uid
	}

	// Оба запроса — total и страница — читаются в одной транзакции со
	// снимком REPEATABLE READ: при READ COMMITTED между ними конкурентная
	// реакция могла добавиться или исчезнуть, и тогда total расходился бы
	// со списком (total: 0 при непустом users либо завышенный total без
	// следующей страницы). Контракт messages.yaml требует, чтобы total
	// совпадал с Reaction.count и не зависел от страницы.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ReactionAuthorsPage{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// Query #1: access check + total. The LEFT JOIN lets us distinguish
	// "message not found" from "not a member" without revealing the chat type.
	//
	// NOT EXISTS (hidden_messages) makes a message the viewer hid
	// indistinguishable from one that never existed: other read endpoints
	// (ListMessages, SearchMessages, ListFavorites, ListPins) do the same,
	// and a hidden message must not leak authors through this path.
	var (
		chatID   string
		isMember bool
		total    int
	)
	err = tx.QueryRowContext(ctx, `
		SELECT m.chat_id::text,
		       (cm.user_id IS NOT NULL) AS is_member,
		       (SELECT COUNT(*) FROM messages.reactions r
		        WHERE r.message_id = m.id AND r.emoji = $3) AS total
		FROM messages.messages m
		LEFT JOIN chats.members cm
		  ON cm.chat_id = m.chat_id AND cm.user_id = $2
		WHERE m.id = $1 AND m.deleted_at IS NULL
		  AND (NOT EXISTS (
		      SELECT 1 FROM messages.hidden_messages hm
		      WHERE hm.message_id = m.id AND hm.user_id = $2
		  )
		    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                WHERE hist.user_id = $2 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
	`, messageID, viewerID, emoji).Scan(&chatID, &isMember, &total)
	if errors.Is(err, sql.ErrNoRows) {
		return ReactionAuthorsPage{}, ErrNotFound
	}
	if err != nil {
		return ReactionAuthorsPage{}, err
	}
	if !isMember {
		return ReactionAuthorsPage{}, ErrForbidden
	}
	_ = chatID // only needed to verify access; not exposed to callers

	// Query #2: the page itself, in the same snapshot as the total above.
	// viewer_privacy / viewer_blocks_owner / viewer_exceptions are
	// intentionally omitted — the "Photo" rule does not read them, see
	// Decide: photo visibility is one-way and decided by the owner
	// (applyPeerPrivacy in service.go).
	rows, err := tx.QueryContext(ctx, `
		SELECT r.user_id::text,
		       au.username,
		       COALESCE(up.first_name, au.first_name, ''),
		       COALESCE(up.last_name, au.last_name, ''),
		       COALESCE(up.avatar_url, ''),
		       r.created_at,
		       ps.privacy_settings,
		       EXISTS(SELECT 1 FROM users.blocked_users b
		              WHERE b.user_id = r.user_id AND b.blocked_user_id = $2) AS owner_blocks_viewer,
		       (SELECT jsonb_object_agg(e.rule, e.allow)
		        FROM users.privacy_exceptions e
		        WHERE e.owner_id = r.user_id AND e.user_id = $2) AS owner_exceptions
		FROM messages.reactions r
		JOIN auth.users au ON au.id = r.user_id
		LEFT JOIN users.profiles up ON up.user_id = r.user_id
		LEFT JOIN users.settings ps ON ps.user_id = r.user_id
		WHERE r.message_id = $1
		  AND r.emoji = $3
		  AND ($4::timestamptz IS NULL
		       OR (r.created_at, r.user_id) < ($4, $5::uuid))
		ORDER BY r.created_at DESC, r.user_id DESC
		LIMIT $6
	`, messageID, viewerID, emoji, cursorTime, cursorUserID, limit+1)
	if err != nil {
		return ReactionAuthorsPage{}, err
	}

	users := make([]ReactionAuthor, 0, limit)
	var (
		lastCreatedAt time.Time
		lastUserID    string
		hasMore       bool
	)

	for rows.Next() {
		if len(users) == limit {
			// The page is already full; the existence of one more row is
			// just a "has next" marker. We don't read or return it so the
			// cursor does not drift past total.
			hasMore = true
			break
		}

		var author ReactionAuthor
		var (
			createdAt                     time.Time
			ownerPrivacy, ownerExceptions []byte
			ownerBlocksViewer             bool
		)
		if err := rows.Scan(
			&author.ID, &author.Username, &author.FirstName, &author.LastName,
			&author.AvatarURL, &createdAt,
			&ownerPrivacy, &ownerBlocksViewer, &ownerExceptions,
		); err != nil {
			_ = rows.Close()
			return ReactionAuthorsPage{}, err
		}

		// Photo visibility is one-way: only the owner (the reaction author)
		// and their relation to the viewer matter here.
		rel := privacy.Relation{
			Self:       author.ID == viewerID,
			Blocked:    ownerBlocksViewer,
			Exceptions: privacy.ParseExceptions(ownerExceptions),
		}
		if !privacy.Decide(privacy.Parse(ownerPrivacy), rel, privacy.Photo) {
			// Drop the avatar from the response instead of failing the request.
			author.AvatarURL = ""
		}

		users = append(users, author)
		lastCreatedAt = createdAt
		lastUserID = author.ID
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return ReactionAuthorsPage{}, err
	}
	// Закрываем курсор до Commit: коммит с открытым rows может ругаться.
	if err := rows.Close(); err != nil {
		return ReactionAuthorsPage{}, err
	}

	// Emit a next-page cursor only when an extra row was observed.
	page := ReactionAuthorsPage{Emoji: emoji, Total: total, Users: users}
	if hasMore {
		page.NextCursor = encodeReactionAuthorsCursor(
			lastCreatedAt.UTC().Format(time.RFC3339Nano),
			lastUserID,
		)
	}

	if err := tx.Commit(); err != nil {
		return ReactionAuthorsPage{}, err
	}
	return page, nil
}

// Message pin types.

type Pin struct {
	ID        string  `json:"id"`
	MessageID string  `json:"messageId"`
	ChatID    string  `json:"chatId"`
	PinnedBy  string  `json:"pinnedBy"`
	PinnedAt  string  `json:"pinnedAt"`
	Message   Message `json:"message"`
}

func (s *Service) ListPins(
	ctx context.Context,
	userID string, chatID string,
) ([]Pin, error) {
	// Получать закреплённые сообщения может только участник чата.
	ok, err := s.isMember(ctx, userID, chatID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrForbidden
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT
			p.id::text,
			p.message_id::text,
			p.chat_id::text,
			p.pinned_by::text,
			p.pinned_at::text,

			m.id::text,
			m.chat_id::text,
			m.sender_id::text,
			COALESCE(up.first_name, au.first_name, au.username, ''),
			COALESCE(up.avatar_url, ''),
			m.content,
			m.entities,
			m.type,
			m.reply_to::text,
			m.metadata,
			m.updated_at > m.created_at,
			m.created_at::text,
			m.updated_at::text,
 EXISTS(SELECT 1 FROM messages.personal_pins pp WHERE pp.message_id = m.id AND pp.user_id = $2)
		FROM messages.pins AS p
		JOIN messages.messages AS m
			ON m.id = p.message_id
			AND m.chat_id = p.chat_id
		LEFT JOIN auth.users AS au
			ON au.id = m.sender_id
		LEFT JOIN users.profiles AS up
			ON up.user_id = m.sender_id
		WHERE p.chat_id = $1
			AND m.deleted_at IS NULL
			AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $2)
			  AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
			              WHERE hist.user_id = $2 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
		ORDER BY p.pinned_at DESC
	`, chatID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	pins := make([]Pin, 0)

	for rows.Next() {
		var pin Pin
		var replyTo sql.NullString
		var metadataBytes []byte

		if err := rows.Scan(
			&pin.ID,
			&pin.MessageID,
			&pin.ChatID,
			&pin.PinnedBy,
			&pin.PinnedAt,

			&pin.Message.ID,
			&pin.Message.ChatID,
			&pin.Message.SenderID,
			&pin.Message.SenderName,
			&pin.Message.SenderAvatar,
			&pin.Message.Content,
			&pin.Message.Entities,
			&pin.Message.Type,
			&replyTo,
			&metadataBytes,
			&pin.Message.IsEdited,
			&pin.Message.CreatedAt,
			&pin.Message.UpdatedAt,
			&pin.Message.IsPersonalPinned,
		); err != nil {
			return nil, err
		}

		if replyTo.Valid {
			replyToValue := replyTo.String
			pin.Message.ReplyTo = &replyToValue
		}

		if len(metadataBytes) > 0 {
			if err := json.Unmarshal(metadataBytes, &pin.Message.Metadata); err != nil {
				return nil, err
			}
		}

		// Сообщение получено из таблицы закреплений.
		pin.Message.IsPinned = true
		pin.Message.IsChatPinned = true

		// WHERE m.deleted_at IS NULL гарантирует, что DeletedAt остаётся nil.
		pins = append(pins, pin)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range pins {
		if err := s.hydrateMessageFields(ctx, userID, &pins[i].Message); err != nil {
			return nil, err
		}
	}

	pinned := make([]*Message, len(pins))
	for i := range pins {
		pinned[i] = &pins[i].Message
	}
	return pins, s.hideSenderPhotos(ctx, userID, pinned...)
}

func (s *Service) PinMessage(ctx context.Context, userID, chatID, messageID string) error {

	// Проверяет, что чат существует и что пользователь состоит в чате. Возвращает тип чата, роль пользователя и ошибку.
	chatType, role, err := s.getChatInfo(ctx, userID, chatID)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbidden
		}
		return err
	}

	if role == "member" && chatType != "private" {
		return ErrForbidden
	}

	//  Проверяет, что сообщение существует, оно принадлежит чату с указанным chatID и не было удалено.
	messageExists, err := s.getMessage(ctx, chatID, messageID)

	if err != nil {
		return err
	}

	if !messageExists {
		return ErrNotFound
	}

	result, err := s.db.ExecContext(ctx, `
		INSERT INTO messages.pins (chat_id, message_id, pinned_by)
		VALUES ($1, $2, $3) ON CONFLICT DO NOTHING
	`, chatID, messageID, userID)
	if err != nil {
		return err
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rows == 0 {
		return nil
	}

	if s.ws != nil {
		pins, err := s.ListPins(ctx, userID, chatID)
		if err == nil {
			for _, pin := range pins {
				if pin.MessageID != messageID {
					continue
				}
				payload, marshalErr := messagePinnedPayload(pin)
				if marshalErr == nil {
					s.ws.BroadcastToChat(chatID, payload, "")
				}
				break
			}
		}
	}
	return nil
}

func messagePinnedPayload(pin Pin) ([]byte, error) {
	// Событие уходит всем участникам — без аватара отправителя (#789).
	pin.Message.SenderAvatar = ""
	pin.Message.IsPersonalPinned = false
	return json.Marshal(map[string]any{
		"type":      "message_pinned",
		"chatId":    pin.ChatID,
		"messageId": pin.MessageID,
		"pin":       pin,
	})
}

func (s *Service) UnpinMessage(ctx context.Context, userID, chatID, messageID string) error {

	// Проверяет, что чат существует и что пользователь состоит в чате. Возвращает тип чата, роль пользователя и ошибку.
	chatType, role, err := s.getChatInfo(ctx, userID, chatID)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbidden
		}
		return err
	}

	if role == "member" && chatType != "private" {
		return ErrForbidden
	}

	// Проверяет, что сообщение существует, оно принадлежит чату с указанным chatID и не было удалено.
	messageExists, err := s.getMessage(ctx, chatID, messageID)

	if err != nil {
		return err
	}

	if !messageExists {
		return ErrNotFound
	}

	result, err := s.db.ExecContext(ctx, `DELETE FROM messages.pins WHERE chat_id = $1 AND message_id = $2`, chatID, messageID)
	if err != nil {
		return err
	}

	rows, err := result.RowsAffected()

	if err != nil {
		return err
	}

	if rows == 0 {
		return nil
	}

	if s.ws != nil {
		payload, _ := json.Marshal(map[string]any{"type": "message_unpinned", "chatId": chatID, "messageId": messageID})
		s.ws.BroadcastToChat(chatID, payload, "")
	}
	return nil
}

func (s *Service) SearchMessages(ctx context.Context, userID, query string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id::text, m.chat_id::text, m.sender_id::text,
		       COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(up.avatar_url, ''),
		       m.content, m.entities, m.type,
		       m.reply_to::text, m.metadata,
		       (p.message_id IS NOT NULL), m.updated_at > m.created_at,
		       m.created_at::text, m.updated_at::text, m.deleted_at::text, EXISTS(SELECT 1 FROM messages.personal_pins pp WHERE pp.message_id = m.id AND pp.user_id = $1)
		FROM messages.messages m
		JOIN chats.members cm ON cm.chat_id = m.chat_id AND cm.user_id = $1
		LEFT JOIN auth.users au ON au.id = m.sender_id
		LEFT JOIN users.profiles up ON up.user_id = m.sender_id
		LEFT JOIN messages.pins p ON p.message_id = m.id
		WHERE m.deleted_at IS NULL
		  AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $1)
		    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                WHERE hist.user_id = $1 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
		  AND to_tsvector('simple', m.content) @@ plainto_tsquery('simple', $2)
		ORDER BY m.created_at DESC
		LIMIT $3
	`, userID, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateMessagesFields(ctx, userID, messages); err != nil {
		return nil, err
	}
	return messages, s.hideMessageListPhotos(ctx, userID, messages)
}

func (s *Service) ToggleFavorite(ctx context.Context, userID, messageID string) (bool, error) {
	var dummy int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM messages.favorites WHERE user_id = $1 AND message_id = $2`, userID, messageID).Scan(&dummy)
	if err == nil {
		// Already favorited — remove.
		_, err = s.db.ExecContext(ctx, `DELETE FROM messages.favorites WHERE user_id = $1 AND message_id = $2`, userID, messageID)
		return false, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO messages.favorites (user_id, message_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, messageID)
	return true, err
}

func (s *Service) ListFavorites(ctx context.Context, userID string, limit, offset int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id::text, m.chat_id::text, m.sender_id::text,
		       COALESCE(up.first_name, au.first_name, au.username, ''), COALESCE(up.avatar_url, ''),
		       m.content, m.entities, m.type,
		       m.reply_to::text, m.metadata,
		       (p.message_id IS NOT NULL), m.updated_at > m.created_at,
		       m.created_at::text, m.updated_at::text, m.deleted_at::text, EXISTS(SELECT 1 FROM messages.personal_pins pp WHERE pp.message_id = m.id AND pp.user_id = $1)
		FROM messages.favorites f
		JOIN messages.messages m ON m.id = f.message_id
		LEFT JOIN auth.users au ON au.id = m.sender_id
		LEFT JOIN users.profiles up ON up.user_id = m.sender_id
		LEFT JOIN messages.pins p ON p.message_id = m.id
		WHERE f.user_id = $1 AND m.deleted_at IS NULL
		  AND (NOT EXISTS (SELECT 1 FROM messages.hidden_messages hm WHERE hm.message_id = m.id AND hm.user_id = $1)
		    AND NOT EXISTS (SELECT 1 FROM chats.user_chat_settings hist
		                WHERE hist.user_id = $1 AND hist.chat_id = m.chat_id AND hist.cleared_through >= m.created_at))
		ORDER BY f.created_at DESC
		LIMIT $2 OFFSET $3
	`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateMessagesFields(ctx, userID, messages); err != nil {
		return nil, err
	}
	return messages, nil
}

func (s *Service) CreateCallRoom(ctx context.Context, userID, chatID, callType, callKind, title string) (string, error) {
	var chatType, peerID string
	err := s.db.QueryRowContext(ctx, `
		SELECT c.type, COALESCE((
		  SELECT peer.user_id::text FROM chats.members peer
		  WHERE peer.chat_id = c.id AND peer.user_id <> cm.user_id
		  LIMIT 1
		), '')
		FROM chats.chats c
		JOIN chats.members cm ON cm.chat_id = c.id AND cm.user_id = $2
		WHERE c.id = $1
	`, chatID, userID).Scan(&chatType, &peerID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrForbidden
	}
	if err != nil {
		return "", err
	}
	if chatType == "self" {
		return "", ErrInvalidChatType
	}
	// В MVP звонки только один на один (#715): комната — только в личном
	// чате. Групповые звонки — отдельной задачей, вместе с приглашениями.
	if chatType != "private" {
		return "", ErrGroupCallsUnavailable
	}
	// Проверка до любых записей и создания комнаты в памяти (#714).
	if peerID == "" {
		return "", ErrCallsForbidden
	}
	if err := checkCallPrivacy(ctx, s.db, peerID, userID); err != nil {
		return "", err
	}
	dbCallType := "video"
	if callKind == "audio" || callType == "voice" {
		dbCallType = "voice"
	}
	var roomID string
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO calls.rooms (chat_id, type, title, initiator_id)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text
	`, chatID, dbCallType, title, userID).Scan(&roomID)
	if err == nil {
		// Тип комнаты — от сервера: звонок всегда один на один (#715).
		s.CallRooms().CreateRoom(userID, roomID, "p2p", callKind, chatID, title)
	}
	return roomID, err
}

func (s *Service) GetMlsState(ctx context.Context, chatID string) (int64, string, error) {
	var epoch int64
	var treeState sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT epoch, tree_structure FROM crypto.group_mls_state WHERE chat_id = $1`, chatID).Scan(&epoch, &treeState)
	if err == sql.ErrNoRows {
		return 0, "", nil
	}
	return epoch, treeState.String, err
}

type leaveChatInput struct {
	ChatID string `validate:"required,uuid"`
	UserID string `validate:"required,uuid"`
}

type MemberRemovedEvent struct {
	Type   string `json:"type"`
	ChatID string `json:"chatId"`
	UserID string `json:"userId"`
	Reason string `json:"reason"`
}

// LeaveChat removes a non-owner member from a group chat.
// Private chats are rejected before any membership data is changed.
func (s *Service) LeaveChat(ctx context.Context, userID, chatID string) error {
	const method = "LeaveChat"

	input := leaveChatInput{UserID: userID, ChatID: chatID}
	if err := validate.Struct(input); err != nil {
		slog.WarnContext(ctx, "invalid leave chat input",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return ErrInvalidInput
	}

	// Load the chat type and the caller's role in a single query so that a
	// non-member cannot distinguish "chat does not exist" from "chat exists
	// but is private" by probing LeaveChat with a known UUID. The LEFT JOIN
	// returns a row whenever the chat exists; m.role is NULL for outsiders,
	// which is how membership is detected below.
	var (
		chatType string
		role     sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT c.type, m.role
		FROM chats.chats c
		LEFT JOIN chats.members m
		  ON m.chat_id = c.id AND m.user_id = $2
		WHERE c.id = $1
	`, chatID, userID).Scan(&chatType, &role)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			slog.WarnContext(ctx, "chat not found",
				"layer", "service",
				"method", method,
				"user_id", userID,
				"chat_id", chatID,
			)
			return ErrNotFound
		}
		slog.ErrorContext(ctx, "failed to load chat type and member role",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}

	// Membership is checked before the chat type so that outsiders always
	// receive ErrForbidden, regardless of whether the chat is private or
	// group. Returning ErrInvalidChatType for a non-member would leak the
	// chat's type to anyone who knows its UUID.
	if !role.Valid {
		slog.WarnContext(ctx, "leave attempted by non-member",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
		)
		return ErrForbidden
	}

	// Leaving is only supported for group chats.
	if chatType != "group" {
		slog.WarnContext(ctx, "leave is not allowed for non-group chat",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"chat_type", chatType,
		)
		return ErrInvalidChatType
	}

	// The owner must transfer ownership before leaving.
	if role.String == "owner" {
		slog.WarnContext(ctx, "owner must transfer ownership before leaving",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
		)
		return ErrOwnershipTransferRequired
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		slog.ErrorContext(ctx, "failed to begin transaction",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}

	defer func() { _ = tx.Rollback() }()

	// Snapshot recipients before deletion so remaining members can be notified.
	rows, err := tx.QueryContext(ctx,
		`SELECT user_id FROM chats.members WHERE chat_id = $1`, chatID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to query current members",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}

	var recipients []string
	for rows.Next() {
		var memberID string
		if err := rows.Scan(&memberID); err != nil {
			_ = rows.Close()
			slog.ErrorContext(ctx, "failed to scan member id",
				"layer", "service",
				"method", method,
				"user_id", userID,
				"chat_id", chatID,
				"error", err,
			)
			return err
		}
		if memberID != userID {
			recipients = append(recipients, memberID)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		slog.ErrorContext(ctx, "failed to iterate members",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}
	_ = rows.Close()

	// Remove per-user chat data and membership atomically.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM crypto.chat_encryption_keys WHERE chat_id = $1 AND user_id = $2`,
		chatID, userID,
	); err != nil {
		slog.ErrorContext(ctx, "failed to delete encryption keys",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM chats.user_chat_settings WHERE user_id = $1 AND chat_id = $2`,
		userID, chatID,
	); err != nil {
		slog.ErrorContext(ctx, "failed to delete chat settings",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}

	res, err := tx.ExecContext(ctx,
		`DELETE FROM chats.members WHERE chat_id = $1 AND user_id = $2 AND role <> 'owner'`,
		chatID, userID,
	)
	if err != nil {
		slog.ErrorContext(ctx, "failed to delete member",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		slog.WarnContext(ctx, "member not removed",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
		)
		return ErrForbidden
	}

	if err := markKeyRotationNeeded(ctx, tx, chatID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		slog.ErrorContext(ctx, "failed to commit transaction",
			"layer", "service",
			"method", method,
			"user_id", userID,
			"chat_id", chatID,
			"error", err,
		)
		return err
	}

	// Membership changed: drop the cached member list for typing (#866).
	s.invalidateMembers(chatID)

	// Notify remaining members only.
	if s.ws != nil {
		event := MemberRemovedEvent{
			Type:   "chat_member_removed",
			ChatID: chatID,
			UserID: userID,
			Reason: "left",
		}
		payload, err := json.Marshal(event)
		if err != nil {
			slog.ErrorContext(ctx, "failed to marshal member_removed event",
				"layer", "service",
				"method", method,
				"user_id", userID,
				"chat_id", chatID,
				"error", err,
			)
		} else {
			s.ws.BroadcastToUsers(recipients, payload)
		}
	}

	return nil
}

type transferOwnershipInput struct {
	ChatID string `validate:"required,uuid"`
	UserID string `validate:"required,uuid"`
}

func (s *Service) TransferOwnership(ctx context.Context, actorID, chatID, targetUserID string) error {
	// 1. Валидация UUID
	input := transferOwnershipInput{ChatID: chatID, UserID: targetUserID}
	if err := validate.Struct(input); err != nil {
		return ErrInvalidInput
	}

	// 2. Цель ≠ actor
	if targetUserID == actorID {
		return ErrInvalidInput
	}

	// 3. Транзакция: блокируем чат и membership-строку target,
	// проверяем актуального владельца и членство target, обновляем роли.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	var currentOwnerID string
	var chatType string
	err = tx.QueryRowContext(ctx,
		`SELECT owner_id, type FROM chats.chats WHERE id = $1 FOR UPDATE`,
		chatID).Scan(&currentOwnerID, &chatType)
	if err == sql.ErrNoRows {
		_ = tx.Rollback()
		return ErrNotFound
	}
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if chatType != "group" {
		_ = tx.Rollback()
		return ErrInvalidChatType
	}
	if currentOwnerID != actorID {
		_ = tx.Rollback()
		return ErrOwnershipConflict
	}

	var targetRole string
	err = tx.QueryRowContext(ctx,
		`SELECT role FROM chats.members WHERE chat_id = $1 AND user_id = $2 FOR UPDATE`,
		chatID, targetUserID).Scan(&targetRole)
	if err == sql.ErrNoRows {
		_ = tx.Rollback()
		return ErrNotMember
	}
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	// 4.1. Обновить chats.chats.owner_id
	res, err := tx.ExecContext(ctx,
		`UPDATE chats.chats SET owner_id = $1, updated_at = NOW() WHERE id = $2`,
		targetUserID, chatID)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	n, err := res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if n != 1 {
		_ = tx.Rollback()
		return ErrNotFound
	}

	// 4.2. Новый owner в members
	res, err = tx.ExecContext(ctx,
		`UPDATE chats.members SET role = 'owner' WHERE chat_id = $1 AND user_id = $2`,
		chatID, targetUserID)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	n, err = res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if n != 1 {
		_ = tx.Rollback()
		return ErrNotMember
	}

	// 4.3. Прежний owner в member
	res, err = tx.ExecContext(ctx,
		`UPDATE chats.members SET role = 'member' WHERE chat_id = $1 AND user_id = $2`,
		chatID, actorID)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	n, err = res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if n != 1 {
		_ = tx.Rollback()
		return ErrOwnershipConflict
	}

	return tx.Commit()
}

// AssertCanModerate проверяет иерархию ролей: owner модерирует admin/member,
// admin — только member, member — никого.
func AssertCanModerate(actorRole, targetRole string) error {
	switch actorRole {
	case "owner":
		if targetRole == "owner" {
			return ErrCannotModerateTarget
		}
	case "admin":
		if targetRole != "member" {
			return ErrCannotModerateTarget
		}
	default:
		return ErrCannotModerateTarget
	}
	return nil
}

type onlineMembersInput struct {
	ChatID string `validate:"required,uuid"`
	UserID string `validate:"required,uuid"`
}

// ensureGroupMember проверяет существование чата, членство пользователя
// и принадлежность чата к типу "group".
func (s *Service) ensureGroupMember(ctx context.Context, chatID, userID string) error {
	var chatType string
	err := s.db.QueryRowContext(ctx, "SELECT type FROM chats.chats WHERE id = $1", chatID).Scan(&chatType)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	if _, err := s.memberRole(ctx, userID, chatID); err != nil {
		return err
	}

	if chatType != "group" {
		return ErrInvalidChatType
	}
	return nil
}

// membersWithPrivacyQuery — участники чата $1 и всё, что нужно проверке
// приватности для зрителя $2, в обе стороны (#791).
const membersWithPrivacyQuery = `
		SELECT cm.user_id::text, ms.privacy_settings,
		       EXISTS(SELECT 1 FROM users.blocked_users b WHERE b.user_id = cm.user_id AND b.blocked_user_id = $2),
		       (SELECT jsonb_object_agg(e.rule, e.allow) FROM users.privacy_exceptions e WHERE e.owner_id = cm.user_id AND e.user_id = $2),
		       (SELECT vs.privacy_settings FROM users.settings vs WHERE vs.user_id = $2),
		       EXISTS(SELECT 1 FROM users.blocked_users b WHERE b.user_id = $2 AND b.blocked_user_id = cm.user_id),
		       (SELECT jsonb_object_agg(e.rule, e.allow) FROM users.privacy_exceptions e WHERE e.owner_id = $2 AND e.user_id = cm.user_id)
		FROM chats.members cm
		LEFT JOIN users.settings ms ON ms.user_id = cm.user_id
		WHERE cm.chat_id = $1`

// statusVisibleMemberIDs возвращает UUID участников чата, чей статус виден
// viewerID, в порядке их хранения в БД. Решает общая проверка приватности
// (#783, #784): правило «Последняя активность», блокировка и исключения —
// в обе стороны (#791), так же, как для статуса, данных личного чата и
// рассылки присутствия.
func (s *Service) statusVisibleMemberIDs(ctx context.Context, chatID, viewerID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, membersWithPrivacyQuery, chatID, viewerID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	memberIDs := make([]string, 0)
	for rows.Next() {
		var id string
		var settings, exceptions, viewerSettings, viewerExceptions []byte
		var blocked, viewerBlocks bool
		if err := rows.Scan(&id, &settings, &blocked, &exceptions, &viewerSettings, &viewerBlocks, &viewerExceptions); err != nil {
			return nil, err
		}
		pair := privacy.Pair{
			Owner:         privacy.Parse(settings),
			Viewer:        privacy.Parse(viewerSettings),
			OwnerToViewer: privacy.Relation{Self: id == viewerID, Blocked: blocked, Exceptions: privacy.ParseExceptions(exceptions)},
			ViewerToOwner: privacy.Relation{Blocked: viewerBlocks, Exceptions: privacy.ParseExceptions(viewerExceptions)},
		}
		if pair.ExactLastSeen() {
			memberIDs = append(memberIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return memberIDs, nil
}

// GetOnlineMembers возвращает UUID участников группового чата, которые сейчас online
// (по presence.Store). Доступ только для участников чата; личные чаты не поддерживаются.
// Участники, скрывшие статус от userID, в ответ не попадают.
func (s *Service) GetOnlineMembers(ctx context.Context, chatID, userID string) ([]string, error) {
	if err := validate.Struct(onlineMembersInput{ChatID: chatID, UserID: userID}); err != nil {
		return nil, ErrInvalidInput
	}

	if err := s.ensureGroupMember(ctx, chatID, userID); err != nil {
		return nil, err
	}

	memberIDs, err := s.statusVisibleMemberIDs(ctx, chatID, userID)
	if err != nil {
		return nil, err
	}

	return s.presence.OnlineUsers(ctx, memberIDs)
}
