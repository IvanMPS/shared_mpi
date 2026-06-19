# PLC Bridge — инструкция по развёртыванию и работе

## Архитектура

```
TIA Portal / SCADA          server.exe (Windows/Linux)
    |                              |
    | (TCP:102 / MPI)              | WebSocket /ws
    |                              |
  ПЛК S7-300  <-- PC Adapter --> agent.exe (Windows, рядом с ПЛК)
               USB A2
```

Два исполняемых файла:

| Файл | Где запускать | Назначение |
|------|---------------|------------|
| `server/server.exe` | Центральный сервер (Windows или Linux) | Web-UI, REST API, база данных, WS-хаб для агентов |
| `client/agent.exe` | ПК с PC Adapter USB A2, рядом с ПЛК | Подключается к server.exe через WebSocket; пробрасывает COM / USB |

---

## Быстрый старт

### 1. Сервер

**Конфигурация** — создайте `config.json` рядом с `server.exe` (если файла нет, будут использованы значения по умолчанию):

```json
{
  "http_port": 8080,
  "db_path": "plc-bridge.db",
  "setupc_path": "setupc.exe",
  "relay_url": ""
}
```

| Параметр | По умолчанию | Описание |
|----------|-------------|----------|
| `http_port` | `8080` | Порт Web-UI и REST API |
| `db_path` | `plc-bridge.db` | Путь к SQLite-базе данных |
| `setupc_path` | `setupc.exe` | Путь к `setupc.exe` из com0com (нужен для виртуальных COM-пар) |
| `relay_url` | `""` | Если задан — сервер подключается к внешнему relay как мост (см. ниже) |

**Запуск:**

```cmd
server.exe
```

Web-интерфейс откроется на `http://localhost:8080`.

---

### 2. Агент (PC с адаптером)

**Конфигурация** — при первом запуске создаётся `agent.json` автоматически:

```json
{
  "agent_id": "<uuid>",
  "name": "Agent-1",
  "server_url": "ws://192.168.1.100:8080/ws"
}
```

| Параметр | Описание |
|----------|----------|
| `agent_id` | Уникальный ID агента (генерируется один раз) |
| `name` | Отображаемое имя в интерфейсе |
| `server_url` | WebSocket-адрес сервера. Протокол: `ws://` (HTTP) или `wss://` (HTTPS) |

**Запуск:**

```cmd
agent.exe
```

При запуске агент:
1. Устанавливает usbipd-win (если не установлен) — требуется UAC
2. Биндит Siemens PC Adapter USB A2 через `usbipd bind`
3. Подключается к серверу по WebSocket
4. Ожидает команды на открытие COM-туннеля

---

## Web-интерфейс

| Страница | Описание |
|----------|----------|
| **Adapters** | Управление адаптерами (имя, тип подключения, COM-порт или IP) |
| **Tags** | Теги ПЛК: имя, область памяти S7, адрес, тип данных |
| **Monitor** | Текущие значения тегов + статус USB-туннеля |
| **Tunnels** | Активные COM-туннели (виртуальный порт ↔ агент) |
| **COM Pairs** | Управление виртуальными COM-парами через com0com |

---

## Типы адаптеров

### `usb` — PC Adapter USB A2 (MPI)

Используется с ПЛК S7-300 через MPI-шину. Агент и ПК с TIA Portal могут находиться в **разных сетях** — связь идёт только через сервер.

**Архитектура:**

```
ПК агента (у ПЛК)                    ПК сервера (у инженера)
─────────────────                    ───────────────────────
usbipd-win (любая версия)            usbip-win2  ──или──  usbipd-win v4.x
  bind PC Adapter USB A2               VHCI driver (виртуальный USB)
       │                                     │
       │   agent.exe ──WebSocket──► server.exe listener :13240
       │   Connector ◄──────────────────────┘
       └─ localhost:3240 (usbipd stub)

TIA Portal на том же ПК что и server.exe
```

**Установка ПО:**

| ПК | Нужно установить |
|----|-----------------|
| ПК агента (у ПЛК) | [usbipd-win](https://github.com/dorssel/usbipd-win/releases) — любая версия, только для `bind` |
| ПК сервера (TIA Portal) | [usbip-win2](https://github.com/vadimgrn/usbip-win2/releases) *(рекомендуется)* **или** [usbipd-win v4.4.0](https://github.com/dorssel/usbipd-win/releases/tag/v4.4.0) |

> usbip-win2 предпочтительнее: активно поддерживается, работает на Windows 11, подписанный драйвер.  
> usbipd-win v4.x — запасной вариант. **v5.x не подходит** — убрал `--remote`.

**Запуск:**

1. Подключите PC Adapter USB A2 к ПК агента
2. Запустите `agent.exe` — автоматически биндит адаптер: `usbipd bind --busid ...`
3. Запустите `server.exe`
4. В Web-UI создайте адаптер типа `usb`, выберите агента
5. Нажмите **Start** на странице Tunnels
6. server.exe автоматически запустит relay listener и выполнит attach через usbip-win2/usbipd
7. В TIA Portal → Online → Go Online → интерфейс: **PC Adapter USB (Auto)**

### `serial` — COM-порт

Виртуальный COM-туннель: сервер создаёт пару com0com, один конец получает TIA Portal/SCADA, другой конец проброшен через WebSocket к агенту.

**Настройка:**
1. Установите [com0com](https://sourceforge.net/projects/com0com/) и укажите путь к `setupc.exe` в `config.json`
2. Создайте адаптер типа `serial`, укажите COM-порт на стороне агента
3. Запустите туннель на странице Tunnels

### `ethernet` — S7comm через TCP (CP343-1)

Используется, когда к S7-300 добавлен модуль CP343-1 или аналогичный.

Агент подключается к ПЛК по IP:102, читает теги через S7comm (go-s7).

**Настройка:**
1. Создайте адаптер типа `ethernet`, укажите IP-адрес ПЛК
2. Добавьте теги на странице Tags
3. Значения появятся на странице Monitor автоматически

---

## Relay-режим (через промежуточный сервер)

Если сервер недоступен напрямую с ПК агента (разные сети, NAT), можно использовать внешний relay:

```
agent.exe  --ws-->  relay  <--ws--  server.exe
```

1. Разверните relay на публичном сервере
2. В `config.json` сервера укажите:
   ```json
   { "relay_url": "ws://relay.example.com:9090/bridge" }
   ```
3. Агент подключается к тому же relay по обычному WebSocket

---

## Состав папки

```
vpn/
├── server/
│   ├── server.exe          ← запускать на центральном сервере
│   ├── config.json         ← создать вручную (необязательно)
│   └── plc-bridge.db       ← создаётся автоматически
├── client/
│   ├── agent.exe           ← запускать на ПК рядом с ПЛК
│   └── agent.json          ← создаётся автоматически при первом запуске
└── README.md               ← этот файл
```

---

## Сборка из исходников

**Требования:** Go 1.21+, Node.js 18+ (только для пересборки UI)

```cmd
# UI (только при изменении фронтенда)
cd server\ui
npm install
npm run build

# Сервер
cd server
go build -o server.exe .

# Агент
cd client
go build -o agent.exe .\cmd\main.go
```

---

## Известные ограничения

| Ограничение | Причина | Решение |
|-------------|---------|---------|
| usbipd-win v5.x не поддерживает --remote | v5.x убрал эту функцию | Использовать **v4.4.0** |
| Мониторинг тегов S7-300 через MPI невозможен без ПО Siemens | PC Adapter USB A2 требует `s7onlinx.dll` | Добавить CP343-1 Ethernet-модуль к ПЛК |
| com0com требует установки | Драйвер виртуальных COM-портов | Установить com0com, прописать путь к `setupc.exe` |

---

## Порты и сетевые требования

| Порт | Протокол | Описание |
|------|----------|----------|
| `8080` | TCP | Web-UI и REST API сервера |
| `8080/ws` | WebSocket | Подключение агентов |
| `3240` | TCP | usbipd-win (локально, занят службой) |
| `13240` | TCP | USB relay сервера (Linux) |
| `102` | TCP | S7comm к ПЛК (только режим ethernet) |
