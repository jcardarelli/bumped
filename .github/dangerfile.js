// Enforces the pull request template (.github/pull_request_template.md)
// on every pull request.

const fs = require("fs");

const TEMPLATE_PATH = ".github/pull_request_template.md";

if (!fs.existsSync(TEMPLATE_PATH)) {
  warn(`Pull request template not found at \`${TEMPLATE_PATH}\`; skipping template enforcement.`);
} else {
  const template = fs.readFileSync(TEMPLATE_PATH, "utf8");
  const sections = [...template.matchAll(/^##\s+(.+)$/gm)].map((match) => match[1].trim());

  const body = danger.github.pr.body || "";
  const missing = sections.filter((section) => !body.includes(`## ${section}`));

  if (missing.length > 0) {
    fail(
      `This pull request does not follow the pull request template in \`${TEMPLATE_PATH}\`. ` +
        `Missing section(s): ${missing.map((section) => `\`## ${section}\``).join(", ")}. ` +
        `Please edit the PR description to include every section (write "None" where a section does not apply).`
    );
  } else {
    message(`Pull request description follows the template in \`${TEMPLATE_PATH}\`.`);
  }
}