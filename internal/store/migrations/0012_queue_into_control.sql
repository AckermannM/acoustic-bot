-- The Queue Permissions fold into playback.control: queueing while nothing
-- plays starts playback, so only those who can stop it may queue. A Role
-- loses its Queue rights and is never given playback.control instead.
DELETE FROM role_permissions
WHERE permission IN ('queue.add', 'queue.add_front', 'queue.manage.own', 'queue.manage.any');
