#!/bin/bash

# --- НАСТРОЙКИ TELEGRAM ---
TG_TOKEN="8517370939:AAFkBsrCN-9PUdzmqv6OC9rshYDyoHLzqCc"
TG_CHAT_ID="321136821"

PORT=8080
BINARY="./tunnl"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOG_FILE="/tmp/tunnl_ssh.log"

send_tg() {
    curl -s -X POST "https://api.telegram.org/bot$TG_TOKEN/sendMessage" \
        -d chat_id="$TG_CHAT_ID" -d text="$1" > /dev/null
}

# 1. ПЕРВИЧНАЯ СТЕРИЛИЗАЦИЯ (Запускается один раз при старте скрипта)
echo "--- Начинаем финальную дезинфекцию ---"
fuser -k -9 $PORT/tcp 2>/dev/null
killall -9 ssh tunnl 2>/dev/null
rm -f $LOG_FILE

# 2. БЕССМЕРТНЫЙ ЦИКЛ
while true; do
    # ПРОВЕРКА И ЗАПУСК СЕРВЕРА
    if ! pgrep -x "tunnl" > /dev/null; then
        echo "⏳ Проверка порта $PORT..."
        fuser -k -9 $PORT/tcp 2>/dev/null
        
        echo "🚀 Запуск бинарника..."
        $BINARY -port $PORT &
        sleep 2
        
        # Читаем токен (он должен быть в папке со скриптом)
        TOKEN=$(cat "$SCRIPT_DIR/token.txt" 2>/dev/null)
        send_tg "🚨 Tunnl Server поднят на базе MiniOS! Токен: $TOKEN"
    fi

    # ЗАПУСК ТУННЕЛЯ
    echo "🌐 Устанавливаем связь с океаном (Serveo)..."
# Добавляем ExitOnForwardFailure и уменьшаем лимит ожидания
ssh -o StrictHostKeyChecking=no \
    -o ServerAliveInterval=10 \
    -o ServerAliveCountMax=2 \
    -o ExitOnForwardFailure=yes \
    -o ConnectTimeout=5 \
    -R 80:127.0.0.1:$PORT serveo.net 2>&1 | while read -r line; do
            
            if [[ $line == *"https://"* ]]; then
                URL=$(echo $line | grep -oE 'https://[a-zA-Z0-9.-]*' | head -1)
                TOKEN=$(cat "$SCRIPT_DIR/token.txt" 2>/dev/null)
                FULL_LINK="$URL/?auth=$TOKEN"
                
                # Сохраняем ссылку в файл
                echo "$FULL_LINK" > "$SCRIPT_DIR/link2token.txt"
                
                # Рапорт в консоль и в Телеге
                echo "================================================================"
                echo "✅ ССЫЛКА ОБНОВЛЕНА: $FULL_LINK"
                echo "================================================================"
                send_tg "✅ Tunnl готов к работе! Ссылка: $FULL_LINK"
            fi
            echo "$line"
        done

    echo "⚠️ Туннель разорван! Реконнект через 5 сек..."
    sleep 5
done