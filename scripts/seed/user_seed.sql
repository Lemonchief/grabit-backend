-- Тестовые пользователи для dev-окружения.
-- keycloak_id соответствует UUID в infra/keycloak/config/grabit.json.
-- Рейтинги выставлены вручную в соответствии с отзывами из rent_seed.sql.
-- Для удаления: user_seed_down.sql

INSERT INTO users (
    id, keycloak_id, email, username,
    first_name, last_name, gender, birth_date, phone, language,
    avg_rating_as_owner, review_count_as_owner,
    avg_rating_as_renter, review_count_as_renter,
    subscription_tier, subscription_expires_at
) VALUES
-- Владельцы
(
    'b0000001-0000-0000-0000-000000000001',
    'a0000001-0000-0000-0000-000000000001',
    'aleksey_petrov@test.ru', 'aleksey_petrov',
    'Алексей', 'Петров', 'male', '1990-03-15', '+79161234501', 'ru',
    5.00, 2, 5.00, 1,
    'premium', NOW() + INTERVAL '30 days'
),
(
    'b0000001-0000-0000-0000-000000000002',
    'a0000001-0000-0000-0000-000000000002',
    'marina_sokolova@test.ru', 'marina_sokolova',
    'Марина', 'Соколова', 'female', '1988-07-22', '+79161234502', 'ru',
    4.00, 1, 4.00, 1,
    'premium', NOW() + INTERVAL '30 days'
),
(
    'b0000001-0000-0000-0000-000000000003',
    'a0000001-0000-0000-0000-000000000003',
    'dmitry_volkov@test.ru', 'dmitry_volkov',
    'Дмитрий', 'Волков', 'male', '1995-11-08', '+79161234503', 'ru',
    0.00, 0, 2.00, 1,
    'free', NULL
),
(
    'b0000001-0000-0000-0000-000000000004',
    'a0000001-0000-0000-0000-000000000004',
    'olga_kuznetsova@test.ru', 'olga_kuznetsova',
    'Ольга', 'Кузнецова', 'female', '1993-04-17', '+79161234504', 'ru',
    3.86, 14, 0.00, 0,
    'premium', NOW() + INTERVAL '30 days'
),
(
    'b0000001-0000-0000-0000-000000000005',
    'a0000001-0000-0000-0000-000000000005',
    'sergey_novikov@test.ru', 'sergey_novikov',
    'Сергей', 'Новиков', 'male', '1985-09-30', '+79161234505', 'ru',
    0.00, 0, 4.00, 1,
    'premium', NOW() + INTERVAL '30 days'
),
-- Арендаторы
(
    'b0000001-0000-0000-0000-000000000006',
    'a0000001-0000-0000-0000-000000000006',
    'anna_fedorova@test.ru', 'anna_fedorova',
    'Анна', 'Фёдорова', 'female', '1992-12-05', '+79161234506', 'ru',
    0.00, 0, 5.00, 2,
    'premium', NOW() + INTERVAL '30 days'
),
(
    'b0000001-0000-0000-0000-000000000007',
    'a0000001-0000-0000-0000-000000000007',
    'ivan_morozov@test.ru', 'ivan_morozov',
    'Иван', 'Морозов', 'male', '1998-06-14', '+79161234507', 'en',
    0.00, 0, 3.75, 4,
    'free', NULL
),
(
    'b0000001-0000-0000-0000-000000000008',
    'a0000001-0000-0000-0000-000000000008',
    'elena_mikhailova@test.ru', 'elena_mikhailova',
    'Елена', 'Михайлова', 'female', '1991-02-28', '+79161234508', 'ru',
    0.00, 0, 4.00, 3,
    'free', NULL
),
(
    'b0000001-0000-0000-0000-000000000009',
    'a0000001-0000-0000-0000-000000000009',
    'artem_smirnov@test.ru', 'artem_smirnov',
    'Артём', 'Смирнов', 'male', '1997-08-19', '+79161234509', 'ru',
    0.00, 0, 3.00, 2,
    'free', NULL
),
(
    'b0000001-0000-0000-0000-000000000010',
    'a0000001-0000-0000-0000-000000000010',
    'natasha_kozlova@test.ru', 'natasha_kozlova',
    'Наташа', 'Козлова', 'female', '1994-01-11', '+79161234510', 'ru',
    0.00, 0, 5.00, 2,
    'free', NULL
);