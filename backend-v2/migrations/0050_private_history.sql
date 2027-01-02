-- NULL сохраняет всю историю. Отдельные сообщения по-прежнему скрываются через hidden_messages.
ALTER TABLE chats.user_chat_settings ADD COLUMN IF NOT EXISTS cleared_through TIMESTAMPTZ;
