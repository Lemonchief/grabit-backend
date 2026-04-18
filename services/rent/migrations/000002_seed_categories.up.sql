INSERT INTO categories (id, parent_id, name, slug, sort_order) VALUES
-- Корневые категории
(1,  NULL, 'Транспорт',       'transport',    1),
(2,  NULL, 'Электроника',     'electronics',  2),
(3,  NULL, 'Инструменты',     'tools',        3),
(4,  NULL, 'Спорт и отдых',   'sport',        4),
(5,  NULL, 'Одежда',          'clothing',     5),
-- Транспорт
(10, 1,   'Велосипеды',       'bicycles',     1),
(11, 1,   'Самокаты',         'scooters',     2),
(12, 1,   'Автомобили',       'cars',         3),
-- Электроника
(20, 2,   'Фотоаппараты',     'cameras',      1),
(21, 2,   'Ноутбуки',         'laptops',      2),
-- Инструменты
(30, 3,   'Электроинструмент','power-tools',  1),
(31, 3,   'Садовый инвентарь','garden-tools', 2),
-- Спорт и отдых
(40, 4,   'Лыжи и сноуборд',  'ski-snowboard',1),
(41, 4,   'Байдарки',         'kayaks',       2);

-- Сбрасываем последовательность SERIAL после ручных INSERT
SELECT setval('categories_id_seq', (SELECT MAX(id) FROM categories));
