-- Bot profiles for Overdo's two tenancy service accounts (2026-12-19). The IDs
-- are the service_accounts.profile_id values tenancy creates in its migration
-- 20261219_01_overdo_conversations.sql; contacts are not required for these
-- bots. bot_overdo is the bot people talk to in the Stawi app, so its name is
-- the one they see. Idempotent: an existing id or handle is left alone.

INSERT INTO profiles (id, created_at, modified_at, version, profile_type_id, properties, handle)
VALUES
    ('dcinh94pf2tc541s3750', NOW(), NOW(), 1, 'bjt4h376abi8cg3kgr80',
     '{"au_name":"service-overdo", "description": "Service account bot (service-overdo)"}', 'service.overdo'),
    ('dcinh94pf2tc541s37c0', NOW(), NOW(), 1, 'bjt4h376abi8cg3kgr80',
     '{"au_name":"Overdo", "description": "Service account bot (bot-overdo)"}', 'bot.overdo')
ON CONFLICT DO NOTHING;
