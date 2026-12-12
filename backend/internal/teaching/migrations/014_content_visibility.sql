-- Visibility does not include enrollment or learning_open: those are separate
-- access checks, and closing the learning entrance must never remove scores.
CREATE VIEW lesson_access_v14 AS
SELECT l.*,
       l.is_visible AND coalesce(ch.is_visible,true) AS effective_visible,
       l.is_free_preview OR coalesce(ch.is_free_preview,false) AS preview_enabled
FROM lessons l LEFT JOIN chapters ch ON ch.id=l.chapter_id AND ch.course_id=l.course_id;

CREATE VIEW exercise_access_v14 AS
SELECT e.*, l.chapter_id, e.is_visible AND l.effective_visible AS effective_visible
FROM exercises e JOIN lesson_access_v14 l ON l.id=e.lesson_id AND l.course_id=e.course_id;
