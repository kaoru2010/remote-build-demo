#!/bin/bash
# Remote Persistent Worker テストスクリプト

set -e

echo "=== Remote Persistent Worker テスト ==="

# テスト用ディレクトリの準備
rm -rf test_output
mkdir -p test_output

echo "1. ワンショットモード（通常の引数）のテスト"
./worker test_output/normal.txt
echo "   ✓ 正常に完了"

echo "2. ワンショットモード（@argfile形式）のテスト"
./worker @examples/sample_argfile.txt
echo "   ✓ 正常に完了"

echo "3. -flagfile= 形式のテスト"
echo "test_output/flagfile.txt" > test_output/temp_args.txt
./worker -flagfile=test_output/temp_args.txt
echo "   ✓ 正常に完了"

echo "4. --flagfile= 形式のテスト"
echo "test_output/long_flagfile.txt" > test_output/temp_args2.txt
./worker --flagfile=test_output/temp_args2.txt
echo "   ✓ 正常に完了"

echo "5. 生成されたファイルの確認"
echo "   - test_output/normal.txt:"
head -2 test_output/normal.txt | sed 's/^/     /'

echo "   - output/sample.txt (argfile経由):"
head -2 output/sample.txt | sed 's/^/     /'

echo "   - test_output/flagfile.txt (-flagfile=):"
head -2 test_output/flagfile.txt | sed 's/^/     /'

echo "   - test_output/long_flagfile.txt (--flagfile=):"
head -2 test_output/long_flagfile.txt | sed 's/^/     /'

echo ""
echo "=== すべてのテストが完了しました！ ==="
echo ""
echo "Persistent Workerモードでの動作確認:"
echo "  ./worker --persistent_worker"
echo "  (Ctrl+Cで終了)" 
