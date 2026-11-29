<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <meta name="robots" content="noindex, nofollow">
    <title>GrabIt — Регистрация</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
    <#if recaptchaRequired?has_content>
        <script src="https://www.google.com/recaptcha/api.js" async defer></script>
    </#if>
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <div class="card-title">Создать аккаунт</div>

        <#if message?has_content>
            <div class="alert alert-${message.type}">${message.summary}</div>
        </#if>

        <form id="kc-register-form" action="${url.registrationAction}" method="post" class="form">

            <div class="form-group">
                <label class="form-label" for="email">Email</label>
                <input id="email" name="email" type="email"
                       class="form-input"
                       value="${(register.formData.email!'')}"
                       autocomplete="email"
                       autofocus />
            </div>

            <#if passwordRequired?has_content>
                <div class="form-group">
                    <label class="form-label" for="password">Пароль</label>
                    <input id="password" name="password" type="password"
                           class="form-input"
                           autocomplete="new-password" />
                </div>

                <div class="form-group">
                    <label class="form-label" for="password-confirm">Подтвердите пароль</label>
                    <input id="password-confirm" name="password-confirm" type="password"
                           class="form-input"
                           autocomplete="new-password" />
                </div>
            </#if>

            <#if recaptchaRequired?has_content>
                <div class="g-recaptcha" data-size="compact" data-sitekey="${recaptchaSiteKey}"></div>
            </#if>

            <button type="submit" class="btn-primary">Зарегистрироваться</button>
        </form>

        <div class="card-footer">
            <a href="${url.loginUrl}" class="link">Уже есть аккаунт? Войти</a>
        </div>
    </div>

</div>
</body>
</html>