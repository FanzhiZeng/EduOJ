// EduOJ 默认文本比对 · C++17
// argv[1] 输入，argv[2] 学生输出，argv[3] 标准答案。
// 忽略每行末尾的空格和制表符、文末空行。保留行首和行内空白。
#include <fstream>
#include <string>
using namespace std;

string normalize(ifstream& file) {
    string text, line;
    while (getline(file, line)) {
        if (!file.eof() && !line.empty() && line.back() == '\r')
            line.pop_back();
        line.erase(line.find_last_not_of(" \t") + 1);
        text += line;
        text += '\n';
    }
    text.erase(text.find_last_not_of('\n') + 1);
    return text;
}

int main(int argc, char* argv[]) {
    if (argc != 4) return 3;
    ifstream out(argv[2]), ans(argv[3]);
    if (!out || !ans) return 3;
    bool equal = normalize(out) == normalize(ans);
    if (out.bad() || ans.bad()) return 3;
    return equal ? 0 : 1;
}
