## GHコマンド関連
.PHONY: setup-gh-login ## ghコマンドでログインを行います

setup-gh-login:
	gh auth login --hostname github.com --web
