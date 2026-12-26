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
    "failed": Definition("Ошибки отправки сообщений", "messages", "delivery"),
    "pending": Definition("Сообщения в ожидании отправки", "messages", "delivery"),
    "successRate": Definition(
        "Доля успешных среди завершённых отправок", "percent", "delivery"
    ),
    "attempts": Definition("Созданные попытки платежа", "payments", "economics"),
    "purchases": Definition("Успешные оплаты", "payments", "economics"),
    "payers": Definition(
        "Уникальные идентифицированные покупатели", "clients", "economics"
    ),
    "paymentRate": Definition("Доля успешных попыток оплаты", "percent", "economics"),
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
        "Вчерашние новые клиенты, активные сегодня (D1)",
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
        "Медиана от первого сообщения до первой попытки оплаты за день",
        "seconds",
        "timing",
        "snapshot",
    ),
    "p95": Definition(
        "P95 от первого сообщения до первой попытки оплаты за день",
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
