## SonarCloud の所見の判定（scripts/sonar-findings）

SONAR_PAGES ?= tmp/sonarcloud/pages
SONAR_SARIF ?= tmp/sonarcloud/sonarcloud.sarif
SONAR_SUMMARY ?= tmp/sonarcloud/summary.md

.PHONY: sonar-findings ## 取得した SonarCloud の所見の頁（SONAR_PAGES）を SARIF と要約に変え、BLOCKER か HIGH があれば落とす
sonar-findings:
	@$(call RUN_SCRIPT,sonar-findings,-pages $(SONAR_PAGES) -sarif $(SONAR_SARIF) -summary $(SONAR_SUMMARY))
