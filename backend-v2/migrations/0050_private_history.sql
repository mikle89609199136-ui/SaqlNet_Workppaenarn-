-- NULL keeps the full history. Individual hides remain in hidden_messages.
ALTER TABLE chats.user_chat_settings ADD COLUMN IF NOT EXISTS cleared_through TIMESTAMPTZ;
