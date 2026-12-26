-- The Slack-only link tables go: chat_links and chat_link_codes have replaced them since
-- 20261129120000_chat_seam.sql, and no supported release reads them. slack_links is copied once
-- more first, for a link completed on an older replica during that release's rolling update; a chat
-- user already in chat_links keeps the row there. slack_link_codes is not copied: its codes live
-- 10 minutes. Dropping a table drops its grants, policies and indexes with it.
INSERT INTO chat_links (provider, workspace_id, user_id, sub, handle, display_name, linked_at, updated_at)
  SELECT 'slack', team_id, user_id, sub, handle, display_name, linked_at, linked_at FROM slack_links
  ON CONFLICT DO NOTHING;

DROP TABLE slack_links;
DROP TABLE slack_link_codes;
