from dataclasses import dataclass


@dataclass(frozen=True)
class Definition:
    name: str
    unit: str
    section: str
    mode: str = "realtime"
    available: bool = True


CATALOG = {
    "active": Definition("Клиенты с входящими сообщениями", "clients", "audience"),
    "added": Definition("Новые подключения к сервису", "clients", "audience"),
    "messages": Definition("Входящие сообщения", "messages", "audience"),
    "converted": Definition(
        "Активные с покупками за тот же период", "clients", "audience"
    ),
    "conversion": Definition(
        "Доля активных с покупкой за период", "percent", "audience"
    ),
    "sent": Definition("Сообщения, принятые платформой", "messages", "delivery"),
    "failed": Definition("Ошибки после попытки отправки", "messages", "delivery"),
    "skipped": Definition(
        "Ответы без подтверждённой попытки отправки", "messages", "delivery"
    ),
    "pending": Definition("Сообщения в ожидании отправки", "messages", "delivery"),
    "successRate": Definition(
        "Доля успешных среди завершённых отправок", "percent", "delivery"
    ),
    "attempts": Definition("Созданные попытки платежа", "payments", "economics"),
    "purchases": Definition("Успешные оплаты", "payments", "economics"),
    "payers": Definition(
        "Уникальные идентифицированные покупатели", "clients", "economics"
    ),
    "successfulAttempts": Definition(
        "Успешные из созданных попыток", "payments", "economics"
    ),
    "completedAttempts": Definition("Завершённые попытки", "payments", "economics"),
    "paymentRate": Definition("Успешные среди всех попыток", "percent", "economics"),
    "completedPaymentRate": Definition(
        "Успешные среди завершённых попыток", "percent", "economics"
    ),
    "orders": Definition("Начатые заказы", "orders", "funnel"),
    "paidOrders": Definition("Оплаченные из начатых заказов", "orders", "funnel"),
    "orderConversion": Definition("Доля оплаченных заказов", "percent", "funnel"),
    "gross": Definition("Сумма оплат", "RUB", "economics"),
    "refunds": Definition("Полные возвраты", "payments", "economics"),
    "returned": Definition("Сумма возвратов", "RUB", "economics"),
    "net": Definition("Оплаты за вычетом возвратов", "RUB", "economics"),
    "ticket": Definition("Средний чек", "RUB", "economics"),
    "wau": Definition(
        "Активные за последние 7 дней", "clients", "audience", "snapshot"
    ),
    "mau": Definition(
        "Активные за последние 30 дней", "clients", "audience", "snapshot"
    ),
    "returning": Definition(
        "Активные сегодня и ранее за 30 дней", "clients", "audience", "snapshot"
    ),
    "retention": Definition(
        "Подключившиеся вчера клиенты, активные сегодня (D1)",
        "percent",
        "audience",
        "snapshot",
    ),
    "arpu": Definition(
        "Сумма оплат на активного клиента", "RUB", "economics", "snapshot"
    ),
    "arppu": Definition(
        "Оплаты известных клиентов на плательщика", "RUB", "economics", "snapshot"
    ),
    "repeats": Definition(
        "Покупки известных клиентов сверх первой за интервал",
        "payments",
        "economics",
        "snapshot",
    ),
    "median": Definition(
        "Медиана от первого сообщения запуска до первого списания",
        "seconds",
        "timing",
        "snapshot",
    ),
    "p95": Definition(
        "P95 от первого сообщения запуска до первого списания",
        "seconds",
        "timing",
        "snapshot",
    ),
    "videoDelivered": Definition(
        "Доставка видео", "videos", "delivery", "realtime", False
    ),
    "apiCost": Definition("Расходы внешних API", "RUB", "economics", "realtime", False),
    "payment24h": Definition(
        "Конверсия в оплату за 24 часа", "percent", "funnel", "snapshot", False
    ),
    "generationP95": Definition(
        "P95 времени генерации", "seconds", "timing", "snapshot", False
    ),
}
