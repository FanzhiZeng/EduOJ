// 按顺序逐项比较。空格、制表符、换行均作分隔符，大小写和数字写法须相同。
#include <fstream>
#include <string>
using namespace std;

int main(int argc, char* argv[]) {
    if (argc != 4) return 3;
    ifstream out(argv[2]), ans(argv[3]);
    if (!out || !ans) return 3;
    string expected, actual;
    while (ans >> expected) {
        if (!(out >> actual) || actual != expected)
            return out.bad() ? 3 : 1;
    }
    if (out >> actual) return 1;
    return ans.bad() || out.bad() ? 3 : 0;
}
