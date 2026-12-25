## SonarCloud の所見の判定（scripts/repo/sonar-findings）

SONAR_PAGES ?= tmp/sonarcloud/pages
SONAR_SUMMARY ?= tmp/sonarcloud/summary.md

.PHONY: sonar-findings ## 取得した SonarCloud の所見の頁（SONAR_PAGES）を要約に変え、BLOCKER か HIGH があれば落とす
sonar-findings:
	@$(call RUN_SCRIPT,repo/sonar-findings,-pages $(SONAR_PAGES) -summary $(SONAR_SUMMARY))
