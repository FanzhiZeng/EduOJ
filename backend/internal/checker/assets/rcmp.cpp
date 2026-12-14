// 按顺序比较有限十进制数，允许科学计数法。每项满足绝对或相对误差即可。
#include <algorithm>
#include <cerrno>
#include <cmath>
#include <cstdlib>
#include <fstream>
#include <string>
using namespace std;

constexpr long double EPS = 1e-6L;

bool number(const string& token, long double& value) {
    if (token.empty() || token.find_first_not_of("0123456789+-.eE") != string::npos)
        return false;
    char* end = nullptr;
    errno = 0;
    value = strtold(token.c_str(), &end);
    return end == token.c_str() + token.size() && errno != ERANGE && isfinite(value);
}

int main(int argc, char* argv[]) {
    if (argc != 4) return 3;
    ifstream out(argv[2]), ans(argv[3]);
    if (!out || !ans) return 3;
    string token;
    bool correct = true;
    while (ans >> token) {
        long double expected, actual;
        if (!number(token, expected)) return 3;  // 标答无效
        if (!(out >> token) || !number(token, actual)) {
            correct = false;
            continue;
        }
        const long double tolerance = EPS * max(1.0L, abs(expected));
        if (actual < expected - tolerance || actual > expected + tolerance)
            correct = false;
    }
    if (out >> token) correct = false;
    if (out.bad() || ans.bad()) return 3;
    return correct ? 0 : 1;
}
