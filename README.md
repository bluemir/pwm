# pwm

HMAC-SHA512와 HJSON 설정 파일 기반의 상태 비저장(stateless) 결정론적 비밀번호 생성기입니다.

기억하고 있는 하나의 마스터 키만 사용하면서도 사용처에 마스터 키를 노출하지 않고, 사용처마다 서로 다른 비밀번호를 쓸 수 있습니다. 비밀번호 자체를 저장하지 않고 마스터 키와 사용처별 salt 및 규칙으로 매번 동일한 비밀번호를 계산합니다.

특히 다음과 같은 상황에서 유용합니다.

- 자주 쓰는 비밀번호(마스터 키)를 유지하면서 사용처마다 다른 비밀번호를 쓰고 싶을 때
- 주기적인 비밀번호 변경과 이전 비밀번호 재사용 금지를 요구하는 곳에서 salt만 회전해 새 비밀번호를 만들고 싶을 때

자세한 알고리즘과 설정 파일 구조는 [동작 원리](docs/how-it-works.md)를 참고하세요.

## 설치

### GitHub Release

[Releases](https://github.com/bluemir/pwm/releases) 페이지에서 운영체제와 아키텍처(`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`)에 맞는 바이너리를 내려받아 `PATH`에 포함되는 디렉터리에 `pwm` 이름으로 두고 실행 권한을 부여합니다.

### Go로 설치

```sh
go install github.com/bluemir/pwm@latest
```

### 소스에서 빌드 및 설치

```sh
git clone https://github.com/bluemir/pwm.git
cd pwm
make install
```

기본 설치 경로는 `~/.local/bin`이며, `INSTALL_DIR` 변수로 변경할 수 있습니다.

```sh
make install INSTALL_DIR=/usr/local/bin
```

## 사용법

### 대화형 실행 (TUI)

인자 없이 `pwm`을 실행하면 터미널 인라인 TUI가 열립니다.

```sh
pwm
```

- 키워드를 입력해 사용처 이름이나 메모를 검색합니다.
- 방향키 또는 `Ctrl+P` / `Ctrl+N`으로 항목을 이동하고 `Enter`로 선택합니다.
- 목록 맨 아래 `[+] 새 사용처`를 선택하면 TUI 안에서 바로 새 항목을 추가하고 비밀번호를 생성할 수 있습니다.
- `Esc`로 이전 단계로 돌아가거나 취소하고, `Ctrl+C`로 종료합니다.

### 파이프 및 클립보드 연동

TUI는 `/dev/tty`로 직접 입출력하고, 생성된 비밀번호만 `stdout`으로 내보냅니다. `stdout`이 파이프나 리다이렉션에 연결된 경우 끝의 개행 문자를 붙이지 않으므로 클립보드 도구와 바로 연결해 사용할 수 있습니다.

```sh
# macOS
pwm | pbcopy

# Linux (Wayland)
pwm | wl-copy

# Linux (X11)
pwm | xclip -selection clipboard
```

특정 사용처를 바로 지정해 복사할 수도 있습니다.

```sh
pwm -f github.com | pbcopy
```

`stdin`이 터미널이 아니면 프롬프트 대신 표준 입력의 첫 줄을 마스터 키로 읽습니다.

```sh
printf '%s\n' "$MASTER_KEY" | pwm -f github.com
```

### 서브커맨드

전역 옵션:

- `-c, --config <path>`: 설정 파일 경로 지정 (기본값: `$PWM_CONFIG`, 없으면 `$XDG_CONFIG_HOME/pwm/config.hjson` 또는 `~/.config/pwm/config.hjson`)
- `-v, --verbose`: 로그 레벨 증가 (반복 지정 가능)
- `--version`: 버전 정보 출력

#### 비밀번호 생성 (`get`, 기본 커맨드)

```sh
pwm                        # TUI로 사용처 선택 후 생성
pwm -f github.com          # 지정한 사용처의 비밀번호 생성
pwm -f github.com -p 1     # 직전 회전 이전의 비밀번호 생성 (1~5)
```

#### 사용처 추가 (`add`)

```sh
pwm add github.com
pwm add github.com -m "개인 계정" -l 24 -s a-z -s A-Z -s 0-9
```

- `--salt <salt>`: salt를 직접 지정 (생략 시 무작위 생성)
- `-l, --length <n>`: 이 사용처의 비밀번호 길이 재정의
- `-s, --symbol <group>`: 이 사용처의 문자 그룹 재정의 (반복 지정 가능)
- `-m, --memo <text>`: 메모
- `--comment <text>`: 설정 파일의 `__comment` 필드

#### 목록 조회 (`list`, 별칭 `ls`)

```sh
pwm list
```

등록된 사용처의 이름, 마지막 회전 시각, 이전 salt 이력 개수, 메모를 표로 출력합니다.

#### 사용처 수정 (`edit`)

```sh
pwm edit github.com -m "회사 계정"
pwm edit github.com -l 16 -s a-z -s A-Z -s 0-9
pwm edit github.com --reset-rule
```

- `--salt <salt>`: 이력을 남기지 않고 현재 salt를 직접 교체
- `-l, --length <n>`, `-s, --symbol <group>`: 길이 또는 문자 그룹 수정
- `--reset-rule`: 사용처에 지정된 규칙 재정의를 초기화하고 기본 규칙 사용
- `-m, --memo <text>`, `--comment <text>`: 메모 또는 `__comment` 수정

#### 비밀번호 회전 (`rotate`)

```sh
pwm rotate github.com
pwm rotate github.com --mute
```

새 salt를 생성하고 기존 salt를 이력(최대 5개)에 보관합니다. 기본 동작에서는 마스터 키를 입력받아 `old:`와 `new:` 비밀번호를 함께 출력하므로 비밀번호 변경 화면에서 바로 복사해 쓸 수 있습니다.

- `--salt <salt>`: 새 salt를 직접 지정
- `--mute`: 마스터 키를 묻지 않고 비밀번호도 출력하지 않은 채 salt만 교체

#### 사용처 삭제 (`remove`, 별칭 `rm`)

```sh
pwm remove github.com
```
