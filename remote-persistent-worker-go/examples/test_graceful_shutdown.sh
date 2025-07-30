#!/bin/bash
# Remote Persistent Worker グレースフルシャットダウンテスト

set -e

echo "=== Graceful Shutdown テスト ==="
echo ""

echo "1. バックグラウンドでPersistent Workerを起動中..."
# stdin を開いたままにするために無限ストリームを使用
exec 3< <(exec tail -f /dev/null)
./worker --persistent_worker <&3 &
WORKER_PID=$!

echo "   Worker PID: $WORKER_PID"
echo "   2秒待機してからSIGINTシグナル（CTRL+C相当）を送信..."
sleep 2

echo "2. SIGINTシグナルを送信（CTRL+C相当）..."
kill -INT $WORKER_PID

echo "   3秒待機してプロセス終了を確認..."
sleep 3

if kill -0 $WORKER_PID 2>/dev/null; then
    echo "   ❌ エラー: プロセスがまだ実行中です！"
    echo "   SIGTERMを試行..."
    kill -TERM $WORKER_PID
    sleep 2
    
    if kill -0 $WORKER_PID 2>/dev/null; then
        echo "   ❌ エラー: SIGTERMでも終了しません！"
        echo "   SIGKILL（kill -9）で強制終了..."
        kill -9 $WORKER_PID
        echo "   ⚠️  SIGKILL使用: グレースフルシャットダウンに失敗"
        exit 1
    else
        echo "   ⚠️  SIGTERMで終了（SIGINTでは終了せず）"
        exit 1
    fi
else
    echo "   ✅ 成功: SIGINTで正常に終了しました！"
fi

# ファイルディスクリプターを閉じる
exec 3<&-

echo ""
echo "=== グレースフルシャットダウンテスト完了 ==="
