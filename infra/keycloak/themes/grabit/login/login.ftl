<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <meta name="robots" content="noindex, nofollow">
    <title>GrabIt — Вход</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
        <span class="brand-tagline">Сервис аренды вещей</span>
    </div>

    <div class="card">

        <#if message?has_content>
            <div class="alert alert-${message.type}">${message.summary}</div>
        </#if>

        <#-- Email + password form -->
        <#if realm.password>
            <form id="kc-form-login" action="${url.loginAction}" method="post" class="form">
                <input type="hidden" id="id-hidden-input" name="credentialId"
                       <#if auth.selectedCredential?has_content>value="${auth.selectedCredential}"</#if>/>

                <#if !usernameHidden??>
                    <div class="form-group">
                        <label class="form-label" for="username">Email</label>
                        <input id="username" name="username" type="text"
                               class="form-input"
                               value="${(login.username!'')}"
                               autocomplete="email"
                               autofocus />
                    </div>
                </#if>

                <div class="form-group">
                    <label class="form-label" for="password">Пароль</label>
                    <input id="password" name="password" type="password"
                           class="form-input"
                           autocomplete="current-password" />
                </div>

                <button id="kc-login" type="submit" class="btn-primary">Войти</button>
            </form>
        </#if>

        <#-- Social providers (Яндекс и др.) -->
        <#if social.providers?? && social.providers?has_content>
            <#if realm.password>
                <div class="divider"><span>или</span></div>
            </#if>
            <div class="social-list">
                <#list social.providers as p>
                    <a id="social-${p.alias}" href="${p.loginUrl}" class="btn-social">
                        Войти через ${p.displayName}
                    </a>
                </#list>
            </div>
        </#if>

        <div class="card-footer">
            <#if realm.resetPasswordAllowed>
                <a href="${url.loginResetCredentialsUrl}" class="link">Забыли пароль?</a>
            </#if>
            <#if realm.registrationAllowed && !usernameHidden??>
                <a href="${url.registrationUrl}" class="link">Регистрация</a>
            </#if>
        </div>

    </div>
</div>
</body>
</html>