# Terminal-mac-wnl

**한국어** · [English](README.en.md)

AI 에이전트 전용 **Linux 데스크톱**을 내 PC 안에 하나 더 띄우고, **터미널 안에서 그 화면을 보면서** 쓰는 도구예요.
Windows, Linux(Ubuntu), macOS에서 똑같이 쓸 수 있어요.

- 에이전트(Claude Code 등)가 이 데스크톱에서 클릭하고, 글자를 치고, 브라우저를 열어요. **내 화면과 마우스는 건드리지 않아요.**
- 데스크톱은 Docker 컨테이너 안에서 돌아가요. 그래서 내 파일이나 설정과 섞이지 않아요.
- 실행 파일 하나(`terminal-wnl`)만 받으면 돼요.

> Apple silicon Mac에서만 되는 [terminal-mac](https://github.com/govijr/terminal-mac)을 Windows·Linux에서도 쓸 수 있게 만든 버전이에요.

---

## 목차

1. [준비물](#준비물)
2. [1단계: Docker 설치](#1단계-docker-설치)
3. [2단계: terminal-wnl 내려받기](#2단계-terminal-wnl-내려받기)
4. [3단계: 데스크톱 켜고 보기](#3단계-데스크톱-켜고-보기)
5. [4단계: AI 에이전트 연결](#4단계-ai-에이전트-연결)
6. [자주 쓰는 명령](#자주-쓰는-명령)
7. [이럴 땐 이렇게 (활용 팁)](#이럴-땐-이렇게-활용-팁)
8. [문제 해결](#문제-해결)
9. [지우는 방법](#지우는-방법)

---

## 준비물

| 항목 | 내용 |
|---|---|
| 운영체제 | Windows 10/11 (64비트), Ubuntu 등 Linux, macOS |
| Docker | 1단계에서 설치해요 |
| 디스크 | 약 3GB (데스크톱 이미지 1.8GB + 여유) |
| 메모리 | 4GB 이상 여유 권장 |
| 인터넷 | 처음 실행할 때 이미지를 한 번 내려받아요 |
| 터미널 (화면을 보려면) | Windows: **Windows Terminal** (Windows 11 기본 포함) · Linux: **kitty**, **WezTerm**, **Ghostty** · macOS: **iTerm2**, **Ghostty**, **kitty** |

> 화면을 터미널에서 보는 건 선택이에요. AI 에이전트만 쓸 거라면 어떤 터미널이든 괜찮아요.

---

## 1단계: Docker 설치

이미 Docker가 있으면 건너뛰세요. 설치됐는지는 터미널에서 `docker version`을 쳐서 `Server:` 항목이 나오면 된 거예요.

### Windows

1. [Docker Desktop 다운로드 페이지](https://www.docker.com/products/docker-desktop/)에서 **Download for Windows**를 눌러 설치해요.
2. 설치 중 **Use WSL 2** 옵션이 나오면 켠 상태로 진행해요.
3. 설치가 끝나면 **Docker Desktop을 실행**해요. 작업 표시줄의 고래 아이콘이 "running"이 되면 준비 완료예요.

> 재부팅하라고 하면 재부팅해요. "WSL 업데이트가 필요하다"는 안내가 나오면 안내대로 `wsl --update`를 실행해요.

### Ubuntu (Linux)

터미널에 아래 두 줄을 그대로 붙여 넣어요. (Docker 공식 설치 스크립트예요.)

```bash
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER
```

그다음 **로그아웃했다가 다시 로그인**해요. (`sudo` 없이 docker를 쓰기 위해서예요.)
확인: `docker version` 을 쳐서 `Server:` 가 보이면 끝이에요.

### macOS

[Docker Desktop for Mac](https://www.docker.com/products/docker-desktop/)을 설치하고 실행해요.
(가볍게 쓰고 싶다면 `brew install colima docker && colima start`도 돼요.)

---

## 2단계: terminal-wnl 내려받기

내 컴퓨터에 맞는 블록 **하나만** 골라서 터미널에 붙여 넣어요.

### Windows (PowerShell)

시작 메뉴에서 **Windows Terminal**(또는 PowerShell)을 열고 붙여 넣어요.

```powershell
New-Item -ItemType Directory -Force "$HOME\bin" | Out-Null
Invoke-WebRequest -Uri "https://github.com/10x4hs/Terminal-mac-wnl/releases/latest/download/terminal-wnl-windows-amd64.exe" -OutFile "$HOME\bin\terminal-wnl.exe"
$p = [Environment]::GetEnvironmentVariable("Path", "User")
if ($p -notlike "*$HOME\bin*") { [Environment]::SetEnvironmentVariable("Path", "$p;$HOME\bin", "User") }
```

**터미널 창을 닫고 새로 연 뒤** 확인해요:

```powershell
terminal-wnl version
```

> ARM 기반 Windows(예: Snapdragon 노트북)라면 주소의 `windows-amd64`를 `windows-arm64`로 바꿔요.

### Ubuntu (Linux)

```bash
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fL -o terminal-wnl "https://github.com/10x4hs/Terminal-mac-wnl/releases/latest/download/terminal-wnl-linux-$ARCH"
chmod +x terminal-wnl
sudo mv terminal-wnl /usr/local/bin/
terminal-wnl version
```

### macOS

```bash
ARCH=$(uname -m | sed 's/x86_64/amd64/')
curl -fL -o terminal-wnl "https://github.com/10x4hs/Terminal-mac-wnl/releases/latest/download/terminal-wnl-darwin-$ARCH"
chmod +x terminal-wnl
sudo mv terminal-wnl /usr/local/bin/
terminal-wnl version
```

`terminal-wnl v0.1.0 ...` 처럼 버전이 나오면 성공이에요.

> 웹 브라우저로 직접 받고 싶다면 [릴리스 페이지](https://github.com/10x4hs/Terminal-mac-wnl/releases/latest)에서 내 운영체제 파일을 받으면 돼요. 파일이 손상되지 않았는지는 같은 페이지의 `SHA256SUMS`로 확인할 수 있어요.

---

## 3단계: 데스크톱 켜고 보기

터미널에서 딱 이것만 치면 돼요.

```bash
terminal-wnl
```

처음 한 번은 데스크톱 이미지(약 1.8GB)를 내려받느라 몇 분 걸려요. 그다음부터는 몇 초면 켜져요.

- 터미널 안에 Linux 데스크톱 화면이 나타나요. **마우스로 클릭하고 키보드로 입력**할 수 있어요.
- 빠져나올 때는 **`Ctrl` + `]`** 를 눌러요. 데스크톱은 꺼지지 않고 뒤에서 계속 돌아가요.
- 다시 보고 싶으면 `terminal-wnl view` 를 쳐요.
- 완전히 끄려면 `terminal-wnl stop` 이에요.

> 화면 대신 "this terminal cannot show images"라는 안내가 나오면, 터미널이 그림을 못 그리는 거예요. 데스크톱은 이미 켜져 있으니 에이전트 연결(4단계)은 그대로 쓸 수 있어요. 화면도 보고 싶다면 [준비물](#준비물)의 터미널을 쓰세요.

---

## 4단계: AI 에이전트 연결

### Claude Code

터미널에서 두 줄을 실행해요.

```bash
claude mcp add terminal-wnl -- terminal-wnl mcp
terminal-wnl skills install
```

이제 Claude Code에 이렇게 말하면 돼요.

> "terminal-wnl 데스크톱에서 크롬으로 example.com 열고 스크린샷 찍어줘"

에이전트는 `screenshot`(화면 보기), `click`(클릭), `type`(글자 입력), `key`(단축키), `scroll`(스크롤), `drag`(끌기), `run`(데스크톱 안에서 명령 실행) 도구를 써요.

### 다른 AI 도구 (Cursor, VS Code, Codex, Windsurf 등)

```bash
terminal-wnl mcp --config
```

나온 내용을 그 도구의 **MCP 설정**에 붙여 넣으면 돼요.

---

## 자주 쓰는 명령

| 하고 싶은 것 | 명령 |
|---|---|
| 데스크톱 켜고 화면 보기 | `terminal-wnl` |
| 화면 다시 보기 | `terminal-wnl view` |
| 화면 보기에서 나오기 | `Ctrl` + `]` |
| 데스크톱 끄기 | `terminal-wnl stop` |
| 상태 확인 | `terminal-wnl status` |
| 데스크톱 목록 | `terminal-wnl ls` |
| 데스크톱 안 터미널(bash) 열기 | `terminal-wnl shell` |
| 데스크톱에서 창 띄우기 (바로 돌아옴) | `terminal-wnl exec default -- setsid -f chromium https://example.com` |
| 데스크톱에서 명령 실행 (결과 보기) | `terminal-wnl exec default -- ls -la` |
| 스크린샷 파일로 저장 | `terminal-wnl action default screenshot --output shot.png` |
| 환경 점검 | `terminal-wnl doctor` |
| 전체 도움말 | `terminal-wnl help` |

데스크톱은 이름을 붙여 여러 개 만들 수도 있어요: `terminal-wnl up work` → `terminal-wnl view work`

---

## 이럴 땐 이렇게 (활용 팁)

**내 PC에서 돌리는 개발 서버를 데스크톱 브라우저로 열고 싶어요**
데스크톱 안에서 `localhost` 대신 `host.docker.internal`을 써요.

```bash
terminal-wnl exec default -- setsid -f chromium http://host.docker.internal:3000
```

> `setsid -f`를 붙이면 창만 띄우고 터미널은 바로 돌아와요. 빼면 크롬을 닫을 때까지 터미널이 기다려요.

**내 PC의 프로젝트 폴더를 데스크톱에서 보고 싶어요**
처음 만들 때 `--share`로 폴더를 연결해요. 데스크톱의 `~/shared`에 **읽기 전용**으로 보여요.

```bash
terminal-wnl up --share ./my-project
```

> 이미 만든 데스크톱에는 적용되지 않아요. `terminal-wnl rm default` 로 지운 뒤 다시 만들어요.
> 폴더는 Docker가 접근할 수 있는 곳이어야 해요. 홈 폴더 아래 프로젝트 폴더를 쓰면 대부분 문제없어요.

**화면을 더 크게 쓰고 싶어요**

```bash
terminal-wnl up big --width 1920 --height 1080
```

**데스크톱에 프로그램을 더 깔고 싶어요**
데스크톱 안에서는 비밀번호 없이 `sudo`를 쓸 수 있어요.

```bash
terminal-wnl exec default -- sudo apt-get install -y gimp
```

---

## 문제 해결

| 증상 | 해결 |
|---|---|
| `Docker is not running` | Docker Desktop을 실행해요. Linux는 `sudo systemctl start docker` |
| `docker was not found` | 1단계 Docker 설치를 해요. 설치 직후라면 터미널을 새로 열어요 |
| Linux에서 `permission denied ... docker.sock` | `sudo usermod -aG docker $USER` 후 로그아웃·로그인 |
| Windows에서 `terminal-wnl`을 못 찾음 | 2단계 후 **터미널을 새로 열었는지** 확인해요 |
| 화면이 안 나오고 안내 문구만 나옴 | 그림을 지원하는 터미널을 써요 ([준비물](#준비물) 참고). 강제로 지정하려면 `terminal-wnl view --protocol sixel` (kitty·iterm도 가능) |
| `bind source path does not exist` (`--share` 사용 시) | Docker가 그 폴더를 못 보는 거예요. Docker Desktop은 **Settings → Resources → File sharing**에 폴더를 추가하고, colima는 홈 폴더 아래 폴더를 써요 |
| tmux 안에서 안 됨 | tmux 밖에서 실행해요 (아직 지원하지 않아요) |
| `the desktop "default" is not running` | `terminal-wnl` 또는 `terminal-wnl up` 으로 켜요 |
| 처음 실행이 오래 걸림 | 이미지(1.8GB)를 받는 중이에요. 한 번만 받아요 |
| 뭔가 이상해요 | `terminal-wnl doctor` 결과를 확인해요 |

---

## 지우는 방법

```bash
terminal-wnl rm default --volume     # 데스크톱과 그 안의 파일 삭제
docker image rm ghcr.io/10x4hs/terminal-mac-wnl:0.1.0   # 이미지 삭제 (용량 확보)
```

그다음 실행 파일을 지워요.
- Windows: `Remove-Item "$HOME\bin\terminal-wnl.exe"`
- Linux / macOS: `sudo rm /usr/local/bin/terminal-wnl`

---

## 알아두면 좋은 점 (보안)

- 데스크톱은 Docker 컨테이너라 내 PC의 홈 폴더, 클립보드, 카메라, 마이크에 접근하지 못해요. `--share`로 연결한 폴더만 **읽기 전용**으로 보여요.
- 데스크톱은 인터넷에 연결돼 있고, 안에서는 `sudo`를 쓸 수 있어요. **편하게 쓰는 작업 공간**이지, 악성 코드를 안전하게 돌리는 격리 환경은 아니에요.

## 더 알아보기

- 설계와 동작 원리: [docs/DESIGN.md](docs/DESIGN.md)
- 개발자용 안내(빌드·테스트): [README.en.md](README.en.md#development)

## License

MIT. 터미널 입력 처리와 화면 배치 코드는 terminal-mac(MIT)에서 가져왔어요.
