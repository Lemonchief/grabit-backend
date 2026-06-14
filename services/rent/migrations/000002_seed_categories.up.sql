INSERT INTO categories (id, parent_id, name_ru, name_en, slug, sort_order) VALUES
-- Корневые категории
(1,  NULL, 'Транспорт',       'Transport',            'transport',    1),
(2,  NULL, 'Электроника',     'Electronics',          'electronics',  2),
(3,  NULL, 'Инструменты',     'Tools',                'tools',        3),
(4,  NULL, 'Спорт и отдых',   'Sports & Recreation',  'sport',        4),
(5,  NULL, 'Одежда',          'Clothing',             'clothing',     5),
(6,  NULL, 'Для дома',        'Home',                 'home',         6),
(7,  NULL, 'Детское',         'Kids',                 'kids',         7),
-- Транспорт
(10, 1,   'Велосипеды',            'Bicycles',          'bicycles',     1),
(11, 1,   'Самокаты',              'Scooters',          'scooters',     2),
(12, 1,   'Автомобили',            'Cars',              'cars',         3),
(13, 1,   'Мотоциклы',             'Motorcycles',       'motorcycles',  4),
(14, 1,   'Электросамокаты',       'E-Scooters',        'e-scooters',   5),
(15, 1,   'Лодки и катера',        'Boats & Watercraft', 'boats',       6),
-- Электроника
(20, 2,   'Фотоаппараты',          'Cameras',           'cameras',      1),
(21, 2,   'Ноутбуки',              'Laptops',           'laptops',      2),
(22, 2,   'Проекторы',             'Projectors',        'projectors',   3),
(23, 2,   'Дроны',                 'Drones',            'drones',       4),
(24, 2,   'Игровые консоли',       'Gaming Consoles',   'gaming',       5),
(25, 2,   'Экшн-ка1меры',           'Action Cameras',    'action-cams',  6),
-- Инструменты
(30, 3,   'Электроинструмент',            'Power Tools',            'power-tools',        1),
(31, 3,   'Садовый инвентарь',            'Garden Tools',           'garden-tools',       2),
(32, 3,   'Строительное оборудование',    'Construction Equipment', 'construction-tools', 3),
-- Спорт и отдых
(40, 4,   'Лыжи и сноуборд',   'Ski & Snowboard',    'ski-snowboard', 1),
(41, 4,   'Байдарки',           'Kayaks',             'kayaks',        2),
(42, 4,   'Палатки и кемпинг',  'Tents & Camping',    'camping',       3),
(43, 4,   'SUP-доски',          'SUP Boards',         'sup-boards',    4),
(44, 4,   'Тренажёры',          'Fitness Equipment',  'fitness',       5),
-- Одежда
(50, 5,   'Праздничные наряды',    'Party Wear',         'party-wear',   1),
(51, 5,   'Карнавальные костюмы',  'Carnival Costumes',  'costumes',     2),
(52, 5,   'Горнолыжная одежда',    'Ski Clothing',       'ski-clothing', 3),
-- Для дома
(60, 6,   'Бытовая техника',  'Appliances', 'appliances', 1),
(61, 6,   'Мебель',           'Furniture',  'furniture',  2),
-- Детское
(70, 7,   'Коляски',             'Strollers',       'strollers',  1),
(71, 7,   'Детские велосипеды',  'Kids'' Bicycles', 'kids-bikes', 2),
(72, 7,   'Игрушки и игры',      'Toys & Games',    'toys',       3);

-- Сбрасываем последовательность SERIAL после ручных INSERT
SELECT setval('categories_id_seq', (SELECT MAX(id) FROM categories));