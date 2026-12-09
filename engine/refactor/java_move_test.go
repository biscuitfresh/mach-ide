package refactor

import (
	"path/filepath"
	"strings"
	"testing"

	"mach.dev/engine/doc"
	"mach.dev/engine/text"
)

func makeJavaSnap(t *testing.T, path, content string) doc.BufferSnapshot {
	t.Helper()
	rp, err := text.NewRope(content)
	if err != nil {
		t.Fatalf("NewRope: %v", err)
	}
	return doc.BufferSnapshot{
		ID:       doc.DocID(path),
		Path:     path,
		Language: doc.LangJava,
		Rope:     rp,
	}
}

func TestJavaExtractMethodVariableAndCodeGen(t *testing.T) {
	src := `package com.acme.shop;

public class Order {
    private final String id;
    private int quantity;
    private boolean paid;

    public void process() {
        int total = quantity * 10;
        System.out.println(total);
    }
}
`
	snap := makeJavaSnap(t, "/ws/src/main/java/com/acme/shop/Order.java", src)

	// 1. Extract Java Method inside enclosing class.
	selStart := strings.Index(src, "System.out.println(total);")
	selEnd := selStart + len("System.out.println(total);")
	extPlan, err := PlanExtractFunction(snap, selStart, selEnd, "printTotal")
	if err != nil {
		t.Fatalf("PlanExtractFunction Java: %v", err)
	}
	nextRope := extPlan.Transaction.Steps[0].After.Rope
	got := nextRope.String()
	if !strings.Contains(got, "private void printTotal()") || !strings.Contains(got, "printTotal();") {
		t.Fatalf("unexpected extracted Java method:\n%s", got)
	}

	// 2. Extract Local Variable (`var amount = quantity * 10;`).
	vStart := strings.Index(src, "quantity * 10")
	vEnd := vStart + len("quantity * 10")
	varPlan, err := PlanJavaExtractVariable(snap, vStart, vEnd, "amount")
	if err != nil {
		t.Fatalf("PlanJavaExtractVariable: %v", err)
	}
	vGot := varPlan.Transaction.Steps[0].After.Rope.String()
	if !strings.Contains(vGot, "var amount = quantity * 10;") || !strings.Contains(vGot, "int total = amount;") {
		t.Fatalf("unexpected extracted Java variable:\n%s", vGot)
	}

	// 3. Generate Getters & Setters (skips setter for `final String id`, uses `isPaid` for boolean).
	gsPlan, err := PlanJavaGenerateGettersSetters(snap, 4)
	if err != nil {
		t.Fatalf("PlanJavaGenerateGettersSetters: %v", err)
	}
	gsGot := gsPlan.Transaction.Steps[0].After.Rope.String()
	if !strings.Contains(gsGot, "public String getId()") ||
		strings.Contains(gsGot, "setId(") ||
		!strings.Contains(gsGot, "public int getQuantity()") ||
		!strings.Contains(gsGot, "public void setQuantity(int quantity)") ||
		!strings.Contains(gsGot, "public boolean isPaid()") {
		t.Fatalf("unexpected generated Java getters/setters:\n%s", gsGot)
	}

	// 4. Generate Constructor & toString().
	ctorPlan, err := PlanJavaGenerateConstructor(snap, 4)
	if err != nil {
		t.Fatalf("PlanJavaGenerateConstructor: %v", err)
	}
	if !strings.Contains(ctorPlan.Transaction.Steps[0].After.Rope.String(), "public Order(String id, int quantity, boolean paid)") {
		t.Fatalf("unexpected generated constructor:\n%s", ctorPlan.Transaction.Steps[0].After.Rope.String())
	}

	tsPlan, err := PlanJavaGenerateToString(snap, 4)
	if err != nil {
		t.Fatalf("PlanJavaGenerateToString: %v", err)
	}
	if !strings.Contains(tsPlan.Transaction.Steps[0].After.Rope.String(), "public String toString()") {
		t.Fatalf("unexpected generated toString:\n%s", tsPlan.Transaction.Steps[0].After.Rope.String())
	}
}

func TestPlanMoveFileReferencesJavaMoveAndRename(t *testing.T) {
	// Build fixture paths with filepath so they use the OS separator and match
	// the cleaned keys PlanMoveFileReferences returns (backslashes on Windows).
	root := filepath.FromSlash("/ws")
	srcMainJava := filepath.Join(root, "src", "main", "java", "com", "acme")
	oldUser := filepath.Join(srcMainJava, "model", "User.java")
	newAccount := filepath.Join(srcMainJava, "domain", "Account.java")
	sibling := filepath.Join(srcMainJava, "model", "UserHelper.java")
	service := filepath.Join(srcMainJava, "service", "AuthService.java")
	pom := filepath.Join(root, "pom.xml")

	files := map[string]string{
		newAccount: `package com.acme.model;

public class User {
    public User() {}
    public void verify() {
        UserHelper.check(this);
    }
}
`,
		sibling: `package com.acme.model;

public class UserHelper {
    public static void check(User u) {}
}
`,
		service: `package com.acme.service;

import com.acme.model.User;

public class AuthService {
    private User current;
    private com.acme.model.User backup;
}
`,
		pom: `<project><mainClass>com.acme.model.User</mainClass></project>`,
	}

	updates := PlanMoveFileReferences(root, files, []MovedFile{{OldPath: oldUser, NewPath: newAccount}})
	byPath := make(map[string]string)
	for _, u := range updates {
		byPath[u.Path] = u.Content
	}

	// Moved file: package updated, class & constructor renamed, sibling UserHelper imported!
	accSrc := byPath[newAccount]
	if !strings.Contains(accSrc, "package com.acme.domain;") ||
		!strings.Contains(accSrc, "public class Account") ||
		!strings.Contains(accSrc, "public Account()") ||
		!strings.Contains(accSrc, "import com.acme.model.UserHelper;") {
		t.Fatalf("unexpected moved Account.java:\n%s", accSrc)
	}

	// Sibling left behind in com.acme.model: got `import com.acme.domain.Account;` and renamed `User` -> `Account`!
	sibSrc := byPath[sibling]
	if !strings.Contains(sibSrc, "import com.acme.domain.Account;") ||
		!strings.Contains(sibSrc, "check(Account u)") {
		t.Fatalf("unexpected updated sibling UserHelper.java:\n%s", sibSrc)
	}

	// AuthService: import updated, field types & FQN updated!
	svcSrc := byPath[service]
	if !strings.Contains(svcSrc, "import com.acme.domain.Account;") ||
		!strings.Contains(svcSrc, "private Account current;") ||
		!strings.Contains(svcSrc, "private com.acme.domain.Account backup;") {
		t.Fatalf("unexpected updated AuthService.java:\n%s", svcSrc)
	}

	// pom.xml: mainClass updated!
	if !strings.Contains(byPath[pom], "<mainClass>com.acme.domain.Account</mainClass>") {
		t.Fatalf("expected pom.xml mainClass updated, got:\n%s", byPath[pom])
	}
}
